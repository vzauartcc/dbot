package helpers

import (
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"
)

func GetMemberName(member *discordgo.Member) string {
	if member == nil || member.User == nil {
		return "unknown"
	}

	if strings.TrimSpace(member.Nick) != "" {
		return fmt.Sprintf("%s (%s)", member.Nick, member.User.ID)
	}

	return fmt.Sprintf("%s (%s)", member.User.Username, member.User.ID)
}
