package community

import "github.com/bwmarrin/discordgo"

// requesterIsAdmin reads Discord's Administrator permission (the owner holds
// all) or the policy's admin list. An unreadable permission is no administrator.
func (a *Agent) requesterIsAdmin(turn *discordMessageTurn) bool {
	message := turn.message
	if message == nil || message.Author == nil || message.GuildID == "" {
		return false
	}
	if a.access != nil && a.access.ListsAdmin(message.GuildID, message.Author.ID) {
		return true
	}
	if turn.session == nil {
		return false
	}
	permissions, err := turn.session.State.MessagePermissions(message)
	return err == nil && permissions&discordgo.PermissionAdministrator != 0
}
