package helpbot

import (
	"errors"
	"fmt"

	"github.com/Raytar/helpbot/database"
	"github.com/Raytar/helpbot/models"
	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func (bot *HelpBot) initEvents() {
	// create a handler and bind it to new message events
	bot.client.AddHandler(func(s *discordgo.Session, i *discordgo.InteractionCreate) {
		// middleware
		user := getMember(s, i)
		if i.Member == nil || i.GuildID == "" {
			sendMsg(s, i.User, "This bot only works in a server.")
			return
		}
		bot.log.Info("Received interaction", "interaction_id", i.ID, "guild_id", i.GuildID, "user_id", user.User.ID)
		if i.Type != discordgo.InteractionApplicationCommand {
			return
		}

		// ignore bot messages
		if i.Member.User.Bot {
			return
		}
		bot.discordMessageCreate(s, i)
	})

	bot.client.AddHandler(bot.discordServerJoin)
	bot.client.AddHandler(bot.discordServerUpdate)
}

func (bot *HelpBot) discordServerUpdate(s *discordgo.Session, e *discordgo.GuildUpdate) {
	bot.log.Info("Server updated", "guild_name", e.Name, "guild_id", e.ID)
}

var (
	RoleStudent   = "Student"
	RoleAssistant = "Teaching Assistant"
	Hoist         = true
)

func (bot *HelpBot) discordServerJoin(s *discordgo.Session, e *discordgo.GuildCreate) {
	bot.log.Info("Joined server", "guild_name", e.Name, "guild_id", e.ID, "channel_id", e.SystemChannelID)

	if err := bot.initServer(s, e.ID); err != nil {
		bot.log.Error("Failed to initialize server", "guild_id", e.ID, "error", err)
	}
}

func (bot *HelpBot) discordMessageCreate(s *discordgo.Session, m *discordgo.InteractionCreate) {
	command := m.ApplicationCommandData().Name

	gm := getMember(s, m)
	if gm == nil {
		bot.log.Info("messageCreate: Failed to get guild member:")
		return
	}

	if cmdFunc, ok := bot.commands[command]; ok {
		cmdFunc(m)
		return
	}
	replyMsg(bot.client, m, fmt.Sprintf("'%s' is not a recognized command. See /help for available commands.",
		command))
}

func getMember(s *discordgo.Session, i *discordgo.InteractionCreate) *discordgo.Member {
	if i.Member != nil {
		return i.Member
	}

	return nil
}

// initServer reconciles the server's roles and command definitions.
func (bot *HelpBot) initServer(s *discordgo.Session, guildID string) error {
	// Avoid duplicate role creation when setup events overlap.
	bot.setupMu.Lock()
	defer bot.setupMu.Unlock()
	return bot.initServerLocked(s, guildID)
}

// initServerLocked is also used while configuring a course under setupMu.
func (bot *HelpBot) initServerLocked(s *discordgo.Session, guildID string) error {
	course, err := bot.db.GetCourse(&models.Course{GuildID: guildID})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		choices, err := courseChoices(bot.db)
		if err != nil {
			return err
		}
		command := &discordgo.ApplicationCommand{
			Name:                     "configure",
			Description:              "Configure this server with a course.",
			DefaultMemberPermissions: &permAdmin,
			Options: []*discordgo.ApplicationCommandOption{{
				Name: "course", Type: discordgo.ApplicationCommandOptionString,
				Description: "QuickFeed course ID", Required: true,
			}},
		}
		// Discord allows at most 25 static choices. Larger catalogs can use an ID.
		if len(choices) <= 25 {
			command.Options[0].Choices = choices
		}
		if _, err := s.ApplicationCommandBulkOverwrite(bot.cfg.AppID, guildID, []*discordgo.ApplicationCommand{command}); err != nil {
			return fmt.Errorf("register configuration command: %w", err)
		}
		return nil
	}
	if err != nil {
		return err
	}

	roles, err := s.GuildRoles(guildID)
	if err != nil {
		return fmt.Errorf("get server roles: %w", err)
	}
	roleMap := make(map[string]string)
	for _, role := range roles {
		if role.Name == RoleStudent || role.Name == RoleAssistant {
			roleMap[role.Name] = role.ID
		}
	}
	for _, roleName := range []string{RoleStudent, RoleAssistant} {
		if _, ok := roleMap[roleName]; ok {
			continue
		}
		permission := &permStudent
		if roleName == RoleAssistant {
			permission = &permAssistant
		}
		role, err := s.GuildRoleCreate(guildID, &discordgo.RoleParams{
			Name: roleName, Hoist: &Hoist, Permissions: permission,
		})
		if err != nil {
			return fmt.Errorf("create role %q: %w", roleName, err)
		}
		roleMap[roleName] = role.ID
	}
	bot.setRoles(guildID, roleMap)
	// Replace the complete command set, removing stale names such as /config.
	if _, err := s.ApplicationCommandBulkOverwrite(bot.cfg.AppID, guildID, GetCommands(course)); err != nil {
		return fmt.Errorf("register course commands: %w", err)
	}
	return nil
}

func (bot *HelpBot) createChannel(s *discordgo.Session, guildID, name string, roles ...string) error {
	channel, err := s.GuildChannelCreateComplex(guildID, discordgo.GuildChannelCreateData{
		Name: "test",
		Type: discordgo.ChannelTypeGuildText,
		PermissionOverwrites: []*discordgo.PermissionOverwrite{
			{
				ID:   bot.GetRole(guildID, RoleStudent),
				Type: discordgo.PermissionOverwriteTypeRole,
			},
			{
				ID:   guildID, // Everyone
				Type: discordgo.PermissionOverwriteTypeRole,
				Deny: discordgo.PermissionViewChannel,
			},
		},
	})
	if err != nil {
		bot.log.Error("Failed to create channel", "error", err)
		return err
	}
	bot.log.Info("Created channel", "channel", channel.Name, "channel_id", channel.ID, "guild_id", guildID)
	return nil
}

func courseChoices(db *database.Database) ([]*discordgo.ApplicationCommandOptionChoice, error) {
	var choices []*discordgo.ApplicationCommandOptionChoice
	courses, err := db.GetCourses()
	if err != nil {
		return nil, err
	}

	for _, course := range courses {
		choices = append(choices, &discordgo.ApplicationCommandOptionChoice{
			Name:  fmt.Sprintf("%s %d", course.Name, course.Year),
			Value: fmt.Sprintf("%d", course.CourseID),
		})
	}

	return choices, nil
}
