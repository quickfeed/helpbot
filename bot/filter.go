package helpbot

import (
	"github.com/bwmarrin/discordgo"
)

// hasRoles filters out messages that don't contain any of the given roles.
func (bot *HelpBot) hasRoles(guildID string, gm *discordgo.Member, roles ...string) bool {
	bot.rolesMu.RLock()
	defer bot.rolesMu.RUnlock()
	if gm == nil {
		return false
	}
	guildRoles, ok := bot.roles[guildID]
	if !ok {
		return false
	}

	if len(roles) == 0 {
		return true
	}

	roleIDs := []string{}
	for _, role := range roles {
		if id, ok := guildRoles[role]; ok {
			roleIDs = append(roleIDs, id)
		}
	}

	for _, i := range gm.Roles {
		for _, j := range roleIDs {
			if i == j {
				return true
			}
		}
	}

	return false
}

func (bot *HelpBot) GetRole(guildID, roleName string) string {
	bot.rolesMu.RLock()
	defer bot.rolesMu.RUnlock()
	return bot.roles[guildID][roleName]
}

func (bot *HelpBot) setRoles(guildID string, roles map[string]string) {
	bot.rolesMu.Lock()
	defer bot.rolesMu.Unlock()
	if bot.roles == nil {
		bot.roles = make(map[string]map[string]string)
	}
	bot.roles[guildID] = roles
}
