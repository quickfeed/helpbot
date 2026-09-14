package helpbot

import (
	"errors"
	"fmt"
	"log/slog"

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

	// Check if the server has been registered with a course
	// If not, send a message to the server owner to let them know
	// that the server needs to be registered with a course
	// and that the bot will not work until the server is registered

	_, err := bot.db.GetCourse(&models.Course{GuildID: e.ID})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		bot.log.Error("Failed to get course", "error", err)
		//bot.client.ChannelMessageSend(e.SystemChannelID, "This server has not been configured with a course. Please contact the server owner to configure this server for a course.")

		choices := courseChoices(bot.db)
		if len(choices) == 0 {
			//bot.client.ChannelMessageSend(e.SystemChannelID, "There are no courses available to configure this server with. Please contact the server owner to add a course.")
			return
		}
		// TODO: Add a command to configure the server with a course
		if _, err := bot.client.ApplicationCommandCreate(bot.cfg.AppID, e.ID, &discordgo.ApplicationCommand{
			Name:                     "configure",
			Description:              "Configure this server with a course",
			DefaultMemberPermissions: &permAdmin,
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "course",
					Description: "The course to configure this server with",
					Choices:     choices,
					Required:    true,
				},
			},
		}); err != nil {
			bot.log.Error("Failed to create command", "error", err)
		}
		return
	} else if err != nil {
		bot.log.Error("Failed to get course", "error", err)
		// TODO: Send a message to the server owner to let them know that the bot failed to get the course
		return
	}

	// Create roles and commands for the server
	_ = bot.initServer(s, e.ID)

	// Announce that the bot is online and ready to help
	// TODO: Might be best to send this to the server owner
	// bot.client.ChannelMessageSend(e.SystemChannelID, "HelpBot is online! :robot:")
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

// initServer creates the roles and commands for a server. Roles are created if they do not already exist.
// Commands are created if they do not already exist. If a command already exists, it will be updated.
func (bot *HelpBot) initServer(s *discordgo.Session, guildID string) error {
	course, err := bot.db.GetCourse(&models.Course{GuildID: guildID})
	if err != nil {
		return err
	}
	commands := GetCommands(course)
	// Register slash commands. If a command already exists, it will be updated.
	for _, cmd := range commands {
		bot.log.Info("Registering command", "command", cmd.Name, "guild_id", guildID)
		_, err := bot.client.ApplicationCommandCreate(bot.cfg.AppID, guildID, cmd)
		if err != nil {
			bot.log.Error("Failed to create global command", "command", cmd.Name, "guild_id", guildID, "error", err)
		}
	}

	// Get all roles in the server.
	roles, err := bot.client.GuildRoles(guildID)
	if err != nil {
		bot.log.Error("Failed to get roles", "error", err)
	}

	// Create a map of role name to role ID.
	roleMap := make(map[string]string)
	for _, role := range roles {
		if role.Name == RoleStudent || role.Name == RoleAssistant {
			// Student or Teaching Assistant role already exists.
			bot.log.Info("Role already exists", "role", role.Name, "role_id", role.ID, "guild_id", guildID)
			roleMap[role.Name] = role.ID
			// Skip creating the role.
		}
	}

	// Create roles that don't exist.
	for _, roleName := range []string{RoleStudent, RoleAssistant} {
		if _, ok := roleMap[roleName]; ok {
			// Role already exists.
			continue
		}

		permission := &NoPermission
		if roleName == RoleStudent {
			permission = &permStudent
		} else if roleName == RoleAssistant {
			permission = &permAssistant
		}

		bot.log.Info("Creating role", "role", roleName, "guild_id", guildID)
		role, err := bot.client.GuildRoleCreate(guildID, &discordgo.RoleParams{
			Name:        roleName,
			Hoist:       &Hoist,
			Permissions: permission,
		})
		if err != nil {
			bot.log.Error("Failed to create role", "error", err)
		}
		roleMap[roleName] = role.ID
	}

	bot.roles[guildID] = roleMap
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

func courseChoices(db *database.Database) (choices []*discordgo.ApplicationCommandOptionChoice) {
	courses, err := db.GetCourses()
	if err != nil {
		slog.Error("Failed to get courses", "error", err)
	}

	for _, course := range courses {
		choices = append(choices, &discordgo.ApplicationCommandOptionChoice{
			Name:  fmt.Sprintf("%s %d", course.Name, course.Year),
			Value: fmt.Sprintf("%d", course.CourseID),
		})
	}

	return choices
}
