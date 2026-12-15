package helpbot

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/Raytar/helpbot/database"
	"github.com/Raytar/helpbot/models"
	"github.com/bwmarrin/discordgo"
	qfpb "github.com/quickfeed/quickfeed/qf"
	"gorm.io/gorm"
)

// quickFeedTimeout bounds QuickFeed calls made while handling a command.
const quickFeedTimeout = 10 * time.Second

type command func(m *discordgo.InteractionCreate)

type commandMap map[string]command

func (bot *HelpBot) initCommands() {
	bot.commands = commandMap{
		// base commands
		"help":      bot.helpCommand,
		"register":  bot.registerCommand,
		"configure": bot.configureCommand,

		// student commands
		"gethelp": bot.hasRole(func(m *discordgo.InteractionCreate) { bot.helpRequestCommand(m, "help") }, RoleStudent),
		"approve": bot.hasRole(func(m *discordgo.InteractionCreate) { bot.helpRequestCommand(m, "approve") }, RoleStudent),
		"cancel":  bot.hasRole(bot.cancelRequestCommand, RoleStudent),
		"status":  bot.hasRole(bot.studentStatusCommand, RoleStudent),

		// assistant commands
		"length":         bot.hasRole(bot.lengthCommand, RoleAssistant),
		"list":           bot.hasRole(bot.listCommand, RoleAssistant),
		"next":           bot.hasRole(bot.nextRequestCommand, RoleAssistant),
		"clear":          bot.hasRole(bot.clearCommand, RoleAssistant),
		"unregister":     bot.hasRole(bot.unregisterCommand, RoleAssistant),
		"cancel-waiting": bot.hasRole(bot.assistantCancelCommand, RoleAssistant),
	}
}

var baseHelp = createModal("Available commands",
	``+"```"+`
help:                       Shows this help text
register [course] [GitHub username]: Register your discord account as a student.
`+"```", true)

var studentHelp = createModal("Student Commands",
	``+"```"+`
help:    Shows this help text
gethelp: Request help from a teaching assistant
approve: Get your lab approved by a teaching assistant
cancel:  Cancels your help request and removes you from the queue
status:  Show your position in the queue
`+"```"+`
After requesting help, you can check the response message you got to see your position in the queue.
You will receive a message when you are next in queue.
`, true)

var assistant = createModal("Teaching Assistant Commands",
	``+"```"+`
help:               Shows this help text
length:             Returns the number of students waiting for help.
list <num>:         Lists the next <num> students in the queue.
next:               Removes and returns the first student from the queue.
clear:              Clears the queue!
unregister @user:   Unregisters the mentioned student.
cancel-waiting      Cancels your 'waiting' status.
`+"```", true)

func (bot *HelpBot) helpCommand(m *discordgo.InteractionCreate) {
	// check if the user has the teaching assistant role
	if bot.hasRoles(m.GuildID, m.Member, RoleAssistant) {
		replyModal(bot.client, m, assistant)
		return
	}
	// check if the user has the student role
	if bot.hasRoles(m.GuildID, m.Member, RoleStudent) {
		replyModal(bot.client, m, studentHelp)
		return
	}
	// user has no roles, show base help
	replyModal(bot.client, m, baseHelp)
}

func (bot *HelpBot) helpRequestCommand(m *discordgo.InteractionCreate, requestType string) {
	req := models.HelpRequest{
		StudentUserID: m.Member.User.ID,
		GuildID:       m.GuildID,
		Type:          requestType,
		Done:          false,
	}

	err := bot.db.CreateHelpRequest(&req)
	if err != nil {
		bot.log.Error("helpRequest: failed to create new request", "error", err)
		replyMsg(bot.client, m, fmt.Sprintf("An error occurred while creating your request: %s", err.Error()))
		return
	}

	pos, err := bot.db.GetQueuePosition(m.GuildID, m.Member.User.ID)
	if err != nil {
		bot.log.Error("helpRequest: failed to get pos in queue after creating request", "error", err)
		replyMsg(bot.client, m, "An error occurred while creating your request.")
		return
	}

	replyMsg(bot.client, m, fmt.Sprintf("A help request has been created, and you are at position %d in the queue.", pos))
}

func (bot *HelpBot) studentStatusCommand(m *discordgo.InteractionCreate) {
	pos, err := bot.db.GetQueuePosition(m.GuildID, m.Member.User.ID)
	if err != nil {
		bot.log.Error("studentStatus: failed to get position in queue", "error", err)
		replyMsg(bot.client, m, "An error occurred.")
		return
	}
	if pos <= 0 {
		replyMsg(bot.client, m, "You are not in the queue.")
		return
	}
	replyMsg(bot.client, m, fmt.Sprintf("You are at position %d in the queue.", pos))
}

func (bot *HelpBot) cancelRequestCommand(m *discordgo.InteractionCreate) {
	err := bot.db.CancelHelpRequest(m.GuildID, m.Member.User.ID)
	switch {
	case errors.Is(err, database.ErrNoActiveRequest):
		replyMsg(bot.client, m, "You do not have an active help request.")
	case err != nil:
		replyMsg(bot.client, m, "An error occurred while cancelling your request.")
	default:
		replyMsg(bot.client, m, "Your request was cancelled.")
	}
}

func (bot *HelpBot) nextRequestCommand(m *discordgo.InteractionCreate) {
	request, err := bot.db.AssignNextRequest(m.Member.User.ID, m.GuildID)
	if err != nil {
		bot.log.Error("Failed to assign next request", "error", err, "user_id", m.Member.User.ID, "guild_id", m.GuildID)
		replyMsg(bot.client, m, fmt.Sprintf("Failed to assign next request: %s", err))
		return
	}

	if request == nil || request.StudentUserID == "" {
		replyMsg(bot.client, m, "No requests in queue.")
		return
	}
	student, err := bot.client.GuildMember(m.GuildID, request.StudentUserID)
	if err != nil {
		bot.log.Error("Failed to fetch user", "error", err)
		replyMsg(bot.client, m, "An unknown error occurred.")
		return
	}

	if !replyMsg(bot.client, m, fmt.Sprintf("Next '%s' request is by %s.", request.Type, getMentionAndNick(student))) {
		return
	}
	sendMsg(bot.client, student.User, fmt.Sprintf("You will now receive help from %s", getMentionAndNick(m.Member)))
}

func (bot *HelpBot) lengthCommand(m *discordgo.InteractionCreate) {
	requests, err := bot.db.GetWaitingRequests(m.GuildID, 0)
	if err != nil {
		replyMsg(bot.client, m, "An error occurred.")
		return
	}
	var msg string
	if len(requests) == 1 {
		msg = "There is 1 student waiting for help."
	} else {
		msg = fmt.Sprintf("There are %d students waiting for help.", len(requests))
	}
	replyMsg(bot.client, m, msg)
}

func (bot *HelpBot) listCommand(m *discordgo.InteractionCreate) {
	num := 10

	options := m.ApplicationCommandData().Options

	var err error

	if len(options) >= 1 {
		num = int(options[0].IntValue())
	}

	var sb strings.Builder
	requests, err := bot.db.GetWaitingRequests(m.GuildID, num)
	if err != nil {
		replyMsg(bot.client, m, "Failed to get list of requests.")
		return
	}

	if len(requests) == 0 {
		replyMsg(bot.client, m, "There are no open requests.")
		return
	}

	fmt.Fprintf(&sb, "Showing the next %d requests:\n\n", len(requests))
	for i, req := range requests {
		user, err := bot.client.GuildMember(m.GuildID, req.StudentUserID)
		if err != nil {
			bot.log.Error("Failed to obtain user info", "error", err)
			replyMsg(bot.client, m, "An error occurred while sending the message")
			return
		}
		fmt.Fprintf(&sb, "%d. User: %s, Type: %s\n", i+1, getMentionAndNick(user), req.Type)
	}
	replyMsg(bot.client, m, sb.String())
}

func (bot *HelpBot) clearCommand(m *discordgo.InteractionCreate) {
	data := m.ApplicationCommandData().Options
	if len(data) < 1 || data[0].Type != discordgo.ApplicationCommandOptionBoolean {
		replyMsg(bot.client, m, "You must specify whether to clear the queue or not.")
		return
	}

	if !data[0].BoolValue() {
		replyMsg(bot.client, m, "No changes were made to the queue.")
		return
	}

	// TODO: send a message to each student whose request was cleared.
	if err := bot.db.ClearHelpRequests(m.Member.User.ID, m.GuildID); err != nil {
		bot.log.Error("Failed to clear queue", "error", err)
		replyMsg(bot.client, m, "Clear failed due to an error.")
		return
	}

	replyMsg(bot.client, m, "The queue was cleared.")
}

func (bot *HelpBot) registerCommand(m *discordgo.InteractionCreate) {
	// The QuickFeed lookup can outlast Discord's 3-second response deadline.
	if !deferReply(bot.client, m) {
		return
	}
	reply := func(msg string) { editReply(bot.client, m, msg) }

	// Check if course is configured
	course, err := bot.db.GetCourse(&models.Course{GuildID: m.GuildID})
	if err != nil {
		bot.log.Error("Failed to get course", "error", err)
		reply("An unknown error occurred.")
		return
	}

	// Check if role exists
	studentRole := bot.GetRole(m.GuildID, RoleStudent)
	if len(studentRole) == 0 {
		fmt.Printf("Failed to find student role for register command. Message: %+v Data: %+v\n", m.Message, m.Data)
		reply("Failed to find student role.")
		return
	}

	if len(m.ApplicationCommandData().Options) == 0 {
		fmt.Printf("No github login provided for register command. Message: %+v Data: %+v\n", m.Message, m.Data)
		reply("You must include your github username in the command.")
		return
	}
	githubLogin, ok := m.ApplicationCommandData().Options[0].Value.(string)
	if !ok {
		fmt.Printf("Failed to parse github login for register command. Message: %+v Data: %+v\n", m.Message, m.Data)
		reply("You must include your github username in the command.")
		return
	}

	student, err := bot.db.GetStudent(&models.Student{UserID: m.Member.User.ID, GithubLogin: githubLogin})
	if err != nil {
		bot.log.Error("Failed to check for existing user", "error", err)
		reply("An unknown error occurred.")
		return
	}

	if student != nil {
		reply("That github login has already been used to register! If you believe that this is a mistake, please contact a teaching assistant.")
		return
	}

	newStudent := models.Student{
		UserID:      m.Member.User.ID,
		GithubLogin: githubLogin,
	}

	// TODO: query autograder for real name, using github login for now
	ctx, cancel := context.WithTimeout(context.Background(), quickFeedTimeout)
	defer cancel()
	req := &qfpb.EnrollmentRequest{
		FetchMode: &qfpb.EnrollmentRequest_CourseID{CourseID: uint64(course.CourseID)},
	}
	enrollments, err := bot.qf.client.GetEnrollments(ctx, connect.NewRequest(req))
	if err != nil {
		bot.log.Error("Failed to get info from QuickFeed", "error", err)
		reply("Failed to communicate with QuickFeed")
		return
	}

	var enrollment *qfpb.Enrollment
	for _, e := range enrollments.Msg.GetEnrollments() {
		if e.GetUser().GetLogin() == githubLogin {
			enrollment = e
			break
		}
	}

	if enrollment.GetUser() == nil {
		reply("Failed to find your enrollment in the course")
		return
	}

	newStudent.Name = enrollment.GetUser().GetName()
	newStudent.UserID = m.Member.User.ID
	newStudent.GithubLogin = githubLogin
	newStudent.GuildID = m.GuildID

	switch enrollment.GetStatus() {
	case qfpb.Enrollment_STUDENT:
		if err := bot.db.CreateStudent(&newStudent); err != nil {
			reply("An unknown error occurred.")
			return
		}
		if err := bot.client.GuildMemberRoleAdd(m.GuildID, newStudent.UserID, studentRole); err != nil {
			bot.log.Error("Failed to add student role", "error", err)
			reply("Failed to give you the student role.")
			return
		}
	case qfpb.Enrollment_TEACHER:
		if _, err := bot.db.GetOrCreateAssistant(&models.Assistant{
			UserID:  newStudent.UserID,
			GuildID: m.GuildID,
		}); err != nil {
			bot.log.Error("Failed to create assistant", "error", err)
			reply("Failed to create assistant.")
			return
		}
		if err := bot.client.GuildMemberRoleAdd(m.GuildID, newStudent.UserID, bot.GetRole(m.GuildID, RoleAssistant)); err != nil {
			bot.log.Error("Failed to add assistant role", "error", err)
			reply("Failed to give you the assistant role.")
			return
		}
	default: // pending or none (not enrolled)
		bot.log.Error("User is not enrolled in the course", "user_id", newStudent.UserID, "github_login", newStudent.GithubLogin)
		reply("You are not enrolled in the course.")
		return
	}

	if err := bot.client.GuildMemberNickname(m.GuildID, newStudent.UserID, newStudent.Name); err != nil {
		bot.log.Error("Failed to set nick", "error", err)
		reply("Failed to set your nickname.")
		return
	}

	reply("Authentication was successful! You should now have more access to the server. Type /help to see available commands")
}

// unregisterCommand lets an assistant remove a student's registration,
// queued request, Student role and nickname.
func (bot *HelpBot) unregisterCommand(m *discordgo.InteractionCreate) {
	option := commandOptions(m)["user"]
	if option == nil || option.Type != discordgo.ApplicationCommandOptionUser {
		replyMsg(bot.client, m, "Mention the student to unregister.")
		return
	}
	userID := option.UserValue(nil).ID
	studentRole := bot.GetRole(m.GuildID, RoleStudent)
	if studentRole == "" {
		replyMsg(bot.client, m, "The Student role is missing. Ask an administrator to run /configure again.")
		return
	}

	if err := bot.db.DeleteStudent(m.GuildID, userID); err != nil {
		bot.log.Error("Failed to delete student", "guild_id", m.GuildID, "user_id", userID, "error", err)
		replyMsg(bot.client, m, "Failed to delete the student's registration.")
		return
	}
	if err := bot.db.CancelHelpRequest(m.GuildID, userID); err != nil && !errors.Is(err, database.ErrNoActiveRequest) {
		bot.log.Error("Failed to cancel help request of unregistered student", "guild_id", m.GuildID, "user_id", userID, "error", err)
	}
	if err := bot.client.GuildMemberRoleRemove(m.GuildID, userID, studentRole); err != nil {
		bot.log.Error("Failed to remove student role", "guild_id", m.GuildID, "user_id", userID, "error", err)
		replyMsg(bot.client, m, "Registration deleted, but the Student role could not be removed. Remove it manually.")
		return
	}
	if err := bot.client.GuildMemberNickname(m.GuildID, userID, ""); err != nil {
		bot.log.Error("Failed to reset nickname", "guild_id", m.GuildID, "user_id", userID, "error", err)
		replyMsg(bot.client, m, "Student unregistered, but their nickname could not be reset.")
		return
	}
	replyMsg(bot.client, m, fmt.Sprintf("<@%s> was unregistered.", userID))
}

func (bot *HelpBot) assistantCancelCommand(m *discordgo.InteractionCreate) {
	err := bot.db.CancelWaitingAssistant(m.GuildID, m.Member.User.ID)
	if errors.Is(err, database.ErrNotWaiting) {
		replyMsg(bot.client, m, "You were not marked as waiting, so no action was taken.")
		return
	}
	if err != nil {
		replyMsg(bot.client, m, "An error occurred while removing your waiting status.")
		return
	}
	replyMsg(bot.client, m, "Your waiting status was removed (you will have to use /next again to get the next student)")
}

// hasRole returns a function that checks if the user has the specified role, and then calls the original function.
// If the user does not have the role, a message is sent to the user saying that they do not have permission to use the command.
// This function is used to wrap the command functions to check if the user has the required role.
func (bot *HelpBot) hasRole(f func(*discordgo.InteractionCreate), roles ...string) func(*discordgo.InteractionCreate) {
	return func(m *discordgo.InteractionCreate) {
		if !bot.hasRoles(m.GuildID, m.Member, roles...) {
			replyMsg(bot.client, m, "You do not have permission to use this command.")
			return
		}
		f(m)
	}
}

func (bot *HelpBot) configureCommand(m *discordgo.InteractionCreate) {
	if m.GuildID == "" || m.Member == nil || m.Member.Permissions&(discordgo.PermissionManageGuild|discordgo.PermissionAdministrator) == 0 {
		replyMsg(bot.client, m, "You need Manage Server permission to configure a course.")
		return
	}
	option := commandOptions(m)["course"]
	if option == nil || option.Type != discordgo.ApplicationCommandOptionString {
		replyMsg(bot.client, m, "Select a QuickFeed course or provide its numeric ID.")
		return
	}
	value, ok := option.Value.(string)
	courseID, err := strconv.ParseInt(value, 10, 64)
	if !ok || err != nil || courseID <= 0 {
		replyMsg(bot.client, m, "Provide a valid numeric QuickFeed course ID.")
		return
	}
	if !deferReply(bot.client, m) {
		return
	}
	reply := func(msg string) { editReply(bot.client, m, msg) }
	bot.setupMu.Lock()
	defer bot.setupMu.Unlock()
	course, err := bot.db.GetCourse(&models.Course{CourseID: courseID})
	if err != nil {
		reply("That QuickFeed course was not found.")
		return
	}
	if course.GuildID != "" && course.GuildID != m.GuildID {
		reply("This course is already configured for another server.")
		return
	}
	current, err := bot.db.GetCourse(&models.Course{GuildID: m.GuildID})
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		reply("Failed to check server configuration.")
		return
	}
	if current != nil && current.CourseID != courseID {
		reply("This server is already configured for another course.")
		return
	}
	course.GuildID = m.GuildID
	if err := bot.db.UpdateCourse(course); err != nil {
		reply("Failed to save server configuration.")
		return
	}
	if err := bot.initServerLocked(bot.client, m.GuildID); err != nil {
		bot.log.Error("Failed to configure server", "guild_id", m.GuildID, "error", err)
		reply("Course saved, but server setup failed. Check the bot's permissions and run /configure again.")
		return
	}
	reply(fmt.Sprintf("Server was configured for course %s", course.Name))
}

func commandOptions(m *discordgo.InteractionCreate) map[string]*discordgo.ApplicationCommandInteractionDataOption {
	options := make(map[string]*discordgo.ApplicationCommandInteractionDataOption)
	for _, option := range m.ApplicationCommandData().Options {
		options[option.Name] = option
	}
	return options
}
