package helpbot

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Raytar/helpbot/models"
	"github.com/bwmarrin/discordgo"
)

func TestUnregisterRemovesMentionedStudent(t *testing.T) {
	var calls []string
	var reply string
	bot := setupTestBot(t, func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/callback") {
			var response discordgo.InteractionResponse
			if err := json.NewDecoder(r.Body).Decode(&response); err != nil {
				t.Fatal(err)
			}
			reply = response.Data.Content
		} else {
			calls = append(calls, r.Method+" "+r.URL.Path)
		}
		return testResponse(r, 200, "{}"), nil
	})
	if err := bot.db.CreateStudent(&models.Student{UserID: "student", GuildID: "guild", GithubLogin: "login"}); err != nil {
		t.Fatal(err)
	}
	if err := bot.db.CreateHelpRequest(&models.HelpRequest{StudentUserID: "student", GuildID: "guild", Type: "help"}); err != nil {
		t.Fatal(err)
	}

	bot.unregisterCommand(testInteraction("unregister", 0, &discordgo.ApplicationCommandInteractionDataOption{
		Name: "user", Type: discordgo.ApplicationCommandOptionUser, Value: "student",
	}))

	want := []string{
		"DELETE /api/v9/guilds/guild/members/student/roles/student-role",
		"PATCH /api/v9/guilds/guild/members/student",
	}
	if strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("Discord calls:\n%s\nwant:\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
	if reply != "<@student> was unregistered." {
		t.Errorf("reply = %q", reply)
	}
	if student, err := bot.db.GetStudent(&models.Student{UserID: "student", GithubLogin: "login"}); err != nil || student != nil {
		t.Errorf("student still registered: %+v, %v", student, err)
	}
	if pos, err := bot.db.GetQueuePosition("guild", "student"); err != nil || pos != 0 {
		t.Errorf("queue position = %d, %v; want 0", pos, err)
	}
}

func TestUnregisterRequiresMention(t *testing.T) {
	var reply string
	bot := setupTestBot(t, func(r *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(r.URL.Path, "/callback") {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		var response discordgo.InteractionResponse
		if err := json.NewDecoder(r.Body).Decode(&response); err != nil {
			t.Fatal(err)
		}
		reply = response.Data.Content
		return testResponse(r, 200, "{}"), nil
	})
	bot.unregisterCommand(testInteraction("unregister", 0))
	if reply != "Mention the student to unregister." {
		t.Errorf("reply = %q", reply)
	}
}
