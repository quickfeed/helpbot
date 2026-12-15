package helpbot

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/Raytar/helpbot/database"
	"github.com/bwmarrin/discordgo"
)

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func testResponse(r *http.Request, status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: r}
}
func setupTestBot(t *testing.T, transport testTransport) *HelpBot {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := database.OpenDatabase(":memory:", logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	client, err := discordgo.New("Bot test-token")
	if err != nil {
		t.Fatal(err)
	}
	client.Client = &http.Client{Transport: transport}
	bot := &HelpBot{cfg: Config{AppID: "app"}, client: client, db: db, log: logger}
	bot.setRoles("guild", map[string]string{RoleStudent: "student-role", RoleAssistant: "assistant-role"})
	bot.initCommands()
	return bot
}
func testInteraction(name string, permissions int64, options ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.InteractionCreate {
	return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		ID: "interaction", AppID: "app", Token: "test-token", GuildID: "guild", Type: discordgo.InteractionApplicationCommand,
		Member: &discordgo.Member{User: &discordgo.User{ID: "user"}, Permissions: permissions},
		Data:   discordgo.ApplicationCommandInteractionData{Name: name, Options: options},
	}}
}
