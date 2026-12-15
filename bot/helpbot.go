package helpbot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/Raytar/helpbot/database"
	"github.com/Raytar/helpbot/models"
	"github.com/bwmarrin/discordgo"
	qfpb "github.com/quickfeed/quickfeed/qf"
)

type Config struct {
	Token              string `json:"token"`
	DBPath             string `json:"database"`
	AppID              string `json:"app_id"`
	QuickFeedAuthToken string `json:"auth_token"`
	QuickFeed          bool   `json:"quickfeed"`
}

type HelpBot struct {
	cfg     Config
	client  *discordgo.Session
	db      *database.Database
	qf      *QuickFeed
	log     *slog.Logger
	courses []*qfpb.Course

	// role mappings
	rolesMu sync.RWMutex
	roles   map[string]map[string]string
	setupMu sync.Mutex

	// command mappings. key is the command name, value is the function to call
	commands commandMap
}

func (bot *HelpBot) Connect(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if bot.client == nil {
		return fmt.Errorf("Discord client is not initialized")
	}
	return bot.client.Open()
}

func (bot *HelpBot) Disconnect() error {
	return errors.Join(bot.client.Close(), bot.db.Close())
}

func GetCommands(course *models.Course) []*discordgo.ApplicationCommand {
	courseChoices := []*discordgo.ApplicationCommandOptionChoice{{
		Name:  fmt.Sprintf("%s %d", course.Name, course.Year),
		Value: fmt.Sprintf("%d", course.CourseID),
	}}
	return []*discordgo.ApplicationCommand{
		{
			Name:        "register",
			Description: "Register using your GitHub username",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Name:        "username",
					Type:        discordgo.ApplicationCommandOptionString,
					Description: "your GitHub username",
					Required:    true,
				},
				{
					Name:        "course",
					Type:        discordgo.ApplicationCommandOptionString,
					Description: "the course you want to register for.",
					Required:    true,
					Choices:     courseChoices,
				},
			},
		},

		{
			Name:        "help",
			Description: "Get a list of all commands.",
		},
		{
			Name:                     "unregister",
			Description:              "Unregister from a course.",
			DefaultMemberPermissions: &permStudent,
			Options: []*discordgo.ApplicationCommandOption{
				{
					Name:        "course",
					Type:        discordgo.ApplicationCommandOptionString,
					Description: "the course you want to unregister from.",
					Required:    true,
					Choices:     courseChoices,
				},
			},
		},
		{
			Name:                     "gethelp",
			DefaultMemberPermissions: &permStudent,
			Description:              "Get help from a teaching assistant.",
		},
		{
			Name:                     "approve",
			DefaultMemberPermissions: &permStudent,
			Description:              "Get your lab approved by a teaching assistant.",
		},
		{
			Name:                     "cancel",
			DefaultMemberPermissions: &permStudent,
			Description:              "Cancels a pending request for help and removes you from the queue.",
		},
		{
			Name:                     "status",
			DefaultMemberPermissions: &permStudent,
			Description:              "Get the status of your help request.",
		},
		{
			Name:                     "list",
			DefaultMemberPermissions: &permAssistant,
			Description:              "List waiting students (default: 10).",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Name:        "number",
					Type:        discordgo.ApplicationCommandOptionInteger,
					Description: "the number of students to list",
					Required:    false,
				},
			},
		},
		{
			Name:                     "length",
			Description:              "Show the number of waiting students.",
			DefaultMemberPermissions: &permAssistant,
		},
		{
			Name:                     "cancel-waiting",
			Description:              "Stop waiting for a new help request.",
			DefaultMemberPermissions: &permAssistant,
		},
		{
			Name:                     "next",
			DefaultMemberPermissions: &permAssistant,
			Description:              "Get the next student in the queue.",
		},
		{
			Name:                     "clear",
			DefaultMemberPermissions: &permAssistant,
			Description:              "Clear the queue of all students waiting for help.",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Name:        "confirm",
					Type:        discordgo.ApplicationCommandOptionBoolean,
					Description: "Confirm that you want to clear the queue. This cannot be undone.",
					Required:    true,
				},
			},
		},
		{
			Name:                     "configure",
			Description:              "Configure this server with a course.",
			DefaultMemberPermissions: &permAdmin,
			Options: []*discordgo.ApplicationCommandOption{
				{
					Name:        "course",
					Type:        discordgo.ApplicationCommandOptionString,
					Description: "the course you want to configure.",
					Required:    true,
					Choices:     courseChoices,
				},
			},
		},
	}
}

var (
	// No permissions
	NoPermission int64 = 0
	// https://discord.com/developers/docs/topics/permissions
	basePermissions int64 = discordgo.PermissionViewChannel |
		discordgo.PermissionSendMessages |
		discordgo.PermissionEmbedLinks |
		discordgo.PermissionAttachFiles |
		discordgo.PermissionAddReactions |
		discordgo.PermissionUseExternalEmojis |
		discordgo.PermissionReadMessageHistory |
		discordgo.PermissionUseApplicationCommands |
		discordgo.PermissionVoiceConnect |
		discordgo.PermissionVoiceSpeak |
		discordgo.PermissionVoiceStreamVideo |
		discordgo.PermissionCreatePublicThreads |
		discordgo.PermissionSendMessagesInThreads
	// Student permissions
	permStudent int64 = basePermissions
	// Teaching assistant permissions
	permAssistant int64 = basePermissions |
		discordgo.PermissionManageNicknames |
		discordgo.PermissionManageRoles |
		discordgo.PermissionManageMessages |
		discordgo.PermissionKickMembers |
		discordgo.PermissionMentionEveryone |
		discordgo.PermissionVoiceMoveMembers |
		discordgo.PermissionManageThreads
	permAdmin int64 = discordgo.PermissionManageGuild
)

func New(cfg Config, log *slog.Logger, qf *QuickFeed) (bot *HelpBot, err error) {
	if log == nil {
		log = slog.Default()
	}
	bot = &HelpBot{cfg: cfg, log: log, qf: qf, roles: make(map[string]map[string]string)}

	if bot.client, err = discordgo.New("Bot " + cfg.Token); err != nil {
		return nil, err
	}

	if bot.db, err = database.OpenDatabase(cfg.DBPath, log); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if courses, err := bot.qf.client.GetCourses(ctx, &connect.Request[qfpb.Void]{}); err != nil {
		_ = bot.db.Close()
		return nil, err
	} else {
		// Update the list of courses in the database
		if err := bot.db.UpdateCourses(courses.Msg.GetCourses()); err != nil {
			_ = bot.db.Close()
			return nil, err
		}
		bot.courses = courses.Msg.GetCourses()
	}

	bot.client.AddHandler(func(s *discordgo.Session, h *discordgo.Ready) {
		if err := s.UpdateGameStatus(0, "Type '/' in chat to see available commands"); err != nil {
			log.Error("Failed to update status", "error", err)
		}
	})

	bot.initCommands()
	bot.initEvents()

	return bot, nil
}
