package helpbot

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/Raytar/helpbot/models"
	"github.com/bwmarrin/discordgo"
)

func TestCommandDefinitions(t *testing.T) {
	bot := &HelpBot{}
	bot.initCommands()
	seen := map[string]bool{}
	for _, command := range GetCommands(&models.Course{CourseID: 42, Name: "course"}) {
		if seen[command.Name] {
			t.Errorf("duplicate command: %s", command.Name)
		}
		seen[command.Name] = true
		if bot.commands[command.Name] == nil {
			t.Errorf("missing handler: %s", command.Name)
		}
		if length := utf8.RuneCountInString(command.Description); length < 1 || length > 100 {
			t.Errorf("invalid description length for %s: %d", command.Name, length)
		}
	}
	for name := range bot.commands {
		if !seen[name] {
			t.Errorf("handler is not registered: %s", name)
		}
	}
}

func TestServerSetupFailures(t *testing.T) {
	for _, fail := range []string{"list roles", "create role", "commands"} {
		t.Run(fail, func(t *testing.T) {
			bot := setupTestBot(t, func(r *http.Request) (*http.Response, error) {
				status, body := 200, "[]"
				switch {
				case strings.HasSuffix(r.URL.Path, "/roles") && r.Method == http.MethodGet:
					if fail == "list roles" {
						status = 403
					} else if fail == "commands" {
						body = `[{"id":"student-role","name":"Student"},{"id":"assistant-role","name":"Teaching Assistant"}]`
					}
				case strings.HasSuffix(r.URL.Path, "/roles") && r.Method == http.MethodPost:
					status = 403
				case strings.HasSuffix(r.URL.Path, "/commands"):
					status = 403
				default:
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				if status == 403 {
					body = `{"message":"Missing Permissions","code":50013}`
				}
				return testResponse(r, status, body), nil
			})
			if err := bot.db.CreateCourse(&models.Course{CourseID: 42, Name: "course", GuildID: "guild"}); err != nil {
				t.Fatal(err)
			}
			if err := bot.initServer(bot.client, "guild"); err == nil {
				t.Error("setup should return the Discord failure")
			}
		})
	}
}

func TestConfigureByIDAndRetry(t *testing.T) {
	var reply string
	registrations := 0
	bot := setupTestBot(t, func(r *http.Request) (*http.Response, error) {
		body := "{}"
		switch {
		case strings.HasSuffix(r.URL.Path, "/roles"):
			body = `[{"id":"student-role","name":"Student"},{"id":"assistant-role","name":"Teaching Assistant"}]`
		case strings.HasSuffix(r.URL.Path, "/commands"):
			if r.Method != http.MethodPut {
				t.Error("must replace the complete command set")
			}
			registrations++
			body = "[]"
		case strings.HasSuffix(r.URL.Path, "/@original"):
			var msg discordgo.WebhookEdit
			if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
				t.Fatal(err)
			}
			reply = *msg.Content
		case strings.HasSuffix(r.URL.Path, "/callback"):
			var response discordgo.InteractionResponse
			if err := json.NewDecoder(r.Body).Decode(&response); err != nil {
				t.Fatal(err)
			}
			if response.Type != discordgo.InteractionResponseDeferredChannelMessageWithSource {
				t.Error("setup must defer the interaction")
			}
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		return testResponse(r, 200, body), nil
	})
	if err := bot.db.CreateCourse(&models.Course{CourseID: 42, Name: "course"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		bot.configureCommand(testInteraction("configure", discordgo.PermissionManageGuild, &discordgo.ApplicationCommandInteractionDataOption{Name: "course", Type: discordgo.ApplicationCommandOptionString, Value: "42"}))
		if !strings.Contains(reply, "configured for course course") {
			t.Fatalf("configuration failed: %s", reply)
		}
	}
	if registrations != 2 {
		t.Errorf("same-course setup must be retryable, got %d registrations", registrations)
	}
	course, err := bot.db.GetCourse(&models.Course{CourseID: 42})
	if err != nil {
		t.Fatal(err)
	}
	if course.GuildID != "guild" {
		t.Error("course ID was not associated with guild")
	}
}

func TestConfigureRejectsUnauthorizedAndInvalidID(t *testing.T) {
	for _, tt := range []struct {
		permissions int64
		value       string
	}{{0, "42"}, {discordgo.PermissionManageGuild, "0"}, {discordgo.PermissionManageGuild, "course"}} {
		bot := setupTestBot(t, func(r *http.Request) (*http.Response, error) {
			if !strings.HasSuffix(r.URL.Path, "/callback") {
				t.Fatalf("rejected configuration made API call: %s", r.URL.Path)
			}
			return testResponse(r, 200, "{}"), nil
		})
		bot.configureCommand(testInteraction("configure", tt.permissions, &discordgo.ApplicationCommandInteractionDataOption{Name: "course", Type: discordgo.ApplicationCommandOptionString, Value: tt.value}))
	}
}

func TestUnconfiguredServerCommand(t *testing.T) {
	for _, count := range []int{1, 26} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			bot := setupTestBot(t, func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodPut || !strings.HasSuffix(r.URL.Path, "/commands") {
					t.Fatalf("unexpected setup request: %s %s", r.Method, r.URL.Path)
				}
				var commands []*discordgo.ApplicationCommand
				if err := json.NewDecoder(r.Body).Decode(&commands); err != nil {
					t.Fatal(err)
				}
				if len(commands) != 1 || commands[0].Name != "configure" {
					t.Fatalf("wrong initial command set: %+v", commands)
				}
				choices := commands[0].Options[0].Choices
				if len(choices) > 25 {
					t.Fatal("too many choices")
				}
				if count == 1 && (len(choices) != 1 || choices[0].Value != "1") {
					t.Errorf("expected numeric course choice: %+v", choices)
				}
				return testResponse(r, 200, "[]"), nil
			})
			for i := 1; i <= count; i++ {
				if err := bot.db.CreateCourse(&models.Course{CourseID: int64(i), Name: "course"}); err != nil {
					t.Fatal(err)
				}
			}
			if err := bot.initServer(bot.client, "guild"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRoleCacheConcurrentAccess(t *testing.T) {
	bot := &HelpBot{}
	var wg sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 1000; i++ {
				bot.setRoles("guild", map[string]string{RoleStudent: "role"})
				bot.GetRole("guild", RoleStudent)
				bot.hasRoles("guild", &discordgo.Member{Roles: []string{"role"}}, RoleStudent)
			}
		}()
	}
	wg.Wait()
}

func TestServerSetupCreatesRolesOnce(t *testing.T) {
	var roles []*discordgo.Role
	commands := 0
	bot := setupTestBot(t, func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/roles") && r.Method == http.MethodGet:
			encoded, err := json.Marshal(roles)
			if err != nil {
				t.Fatal(err)
			}
			return testResponse(r, 200, string(encoded)), nil
		case strings.HasSuffix(r.URL.Path, "/roles") && r.Method == http.MethodPost:
			var params discordgo.RoleParams
			if err := json.NewDecoder(r.Body).Decode(&params); err != nil {
				t.Fatal(err)
			}
			role := &discordgo.Role{ID: fmt.Sprintf("role-%d", len(roles)), Name: params.Name}
			roles = append(roles, role)
			encoded, err := json.Marshal(role)
			if err != nil {
				t.Fatal(err)
			}
			return testResponse(r, 200, string(encoded)), nil
		case strings.HasSuffix(r.URL.Path, "/commands"):
			commands++
			return testResponse(r, 200, "[]"), nil
		default:
			t.Fatalf("unexpected request: %s", r.URL.Path)
			return nil, nil
		}
	})
	if err := bot.db.CreateCourse(&models.Course{CourseID: 42, Name: "course", GuildID: "guild"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := bot.initServer(bot.client, "guild"); err != nil {
			t.Fatal(err)
		}
	}
	if len(roles) != 2 || commands != 2 {
		t.Fatalf("roles=%d, command updates=%d", len(roles), commands)
	}
	if bot.GetRole("guild", RoleStudent) != "role-0" || bot.GetRole("guild", RoleAssistant) != "role-1" {
		t.Error("created roles were not cached")
	}
}
