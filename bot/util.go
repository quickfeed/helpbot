package helpbot

import (
	"fmt"
	"log/slog"

	"github.com/bwmarrin/discordgo"
)

// replyMsg replies to an interaction with a message.
func replyMsg(s *discordgo.Session, m *discordgo.InteractionCreate, msg string) bool {
	err := s.InteractionRespond(m.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Title:   m.ApplicationCommandData().Name,
			Content: msg,
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
	if err != nil {
		slog.Error("Failed to get user", "error", err)
		return false
	}
	return true
}

func replyModal(s *discordgo.Session, m *discordgo.InteractionCreate, resp *discordgo.InteractionResponse) bool {
	if err := s.InteractionRespond(m.Interaction, resp); err != nil {
		slog.Error("Failed to get user", "error", err)
		return false
	}
	return true
}

// sendMsg sends a direct message to a user.
func sendMsg(s *discordgo.Session, u *discordgo.User, msg string) bool {
	channel, err := s.UserChannelCreate(u.ID)
	if err != nil {
		slog.Error("Failed to create private channel", "error", err)
		return false
	}
	s.ChannelMessageSend(channel.ID, msg)
	return true
}

// returns mention plus member's nickname if present, username otherwise.
func getMentionAndNick(gm *discordgo.Member) string {
	name := gm.User.Username
	if gm.Nick != "" {
		name = gm.Nick
	}
	return fmt.Sprintf("%s (%s)", gm.Mention(), name)
}

// deferReply acknowledges a slow command before Discord's response deadline.
func deferReply(s *discordgo.Session, m *discordgo.InteractionCreate) bool {
	if err := s.InteractionRespond(m.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral},
	}); err != nil {
		slog.Error("Failed to acknowledge interaction", "error", err)
		return false
	}
	return true
}

func editReply(s *discordgo.Session, m *discordgo.InteractionCreate, msg string) {
	if _, err := s.InteractionResponseEdit(m.Interaction, &discordgo.WebhookEdit{Content: &msg}); err != nil {
		slog.Error("Failed to update interaction response", "error", err)
	}
}
