package helpers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/vzauartcc/dbot/internal/api/models"
)

var (
	ratingsToString = []string{
		"SUS",
		"OBS",
		"S1",
		"S2",
		"S3",
		"C1",
		"C2",
		"C3",
		"I1",
		"I2",
		"I3",
		"SUP",
		"ADM",
	}
	ErrInvalidGuildID = errors.New("invalid guild id")
	ErrNoChanges      = errors.New("no roles to give or remove")
	ErrNoData         = errors.New("no roles found on member")
	ErrNoSync         = errors.New("missing sync role")
)

func RolesToAdd(cfg *models.Config, user models.User) []string {
	rolesToGive := make([]string, 0)

	webRoles := user.Roles

	webRoles = append(webRoles, user.CertCodes...)

	if user.IsMember {
		if user.IsVisitor {
			webRoles = append(webRoles, "VIS")
		} else {
			webRoles = append(webRoles, "HOME")
		}
	} else {
		webRoles = append(webRoles, "GUEST")
	}

	rating := ""
	if user.Rating >= 0 && user.Rating <= len(ratingsToString) {
		rating = ratingsToString[user.Rating]
	}

	if strings.ToLower(user.HomeFacility) == "zhq" {
		webRoles = append(webRoles, "zhq")
	}

	webRoles = append(webRoles, "sync")

	for _, roleConfig := range cfg.GetManagedRoles() {
		if slices.Contains(webRoles, roleConfig.LookupKey) {
			rolesToGive = append(rolesToGive, roleConfig.RoleID)
		}

		if rating != "" && roleConfig.LookupKey == rating {
			rolesToGive = append(rolesToGive, roleConfig.RoleID)
		}
	}

	return rolesToGive
}

func calculateRoles(
	cfg *models.Config,
	existingRoles []string,
	rolesToGive []string,
) ([]string, []string) {
	managedRoles := make([]string, 0)

	for _, v := range cfg.GetManagedRoles() {
		if v.RoleID != "" {
			managedRoles = append(managedRoles, v.RoleID)
		}
	}

	rolesToRemove := make([]string, 0)
	rolesToAdd := make([]string, 0)

	for _, role := range existingRoles {
		if slices.Contains(managedRoles, role) && !slices.Contains(rolesToGive, role) {
			rolesToRemove = append(rolesToRemove, role)
		}
	}

	for _, role := range rolesToGive {
		if !slices.Contains(existingRoles, role) {
			rolesToAdd = append(rolesToAdd, role)
		}
	}

	return rolesToAdd, rolesToRemove
}

func ExchangeRoles(
	ctx context.Context,
	s *discordgo.Session,
	member *discordgo.Member,
	cfg *models.Config,
	rolesToGive []string,
	reason string,
	requireSyncRole bool,
) []error {
	syncRole := "1"

	for _, role := range cfg.GetManagedRoles() {
		if role.LookupKey == "sync" {
			syncRole = role.RoleID
		}
	}

	if requireSyncRole && !slices.Contains(member.Roles, syncRole) {
		slog.InfoContext(ctx, "Skipping role sync due to missing SYNC role",
			"member", GetMemberName(member),
		)

		return []error{ErrNoSync}
	}

	rolesToAdd, rolesToRemove := calculateRoles(cfg, member.Roles, rolesToGive)

	if len(rolesToAdd) == 0 && len(rolesToRemove) == 0 {
		return []error{ErrNoChanges}
	}

	errors := make([]error, 0)

	slog.InfoContext(ctx, "Role exchange report",
		"member", GetMemberName(member),
		"add", strings.Join(rolesToAdd, ", "),
		"del", strings.Join(rolesToRemove, ", "),
	)

	added := make([]string, 0)

	for _, toAdd := range rolesToAdd {
		if toAdd == "" {
			continue
		}

		err := GuildMemberRoleAdd(s, cfg.GuildID, member.User.ID, toAdd)
		if err != nil {
			errors = append(errors, fmt.Errorf("error giving role %s: %w", toAdd, err))
		} else {
			added = append(added, toAdd)
		}
	}

	removed := make([]string, 0)

	for _, toRemove := range rolesToRemove {
		if toRemove == "" {
			continue
		}

		err := GuildMemberRoleRemove(s, cfg.GuildID, member.User.ID, toRemove)
		if err != nil {
			errors = append(errors, fmt.Errorf("error revoking role %s: %w", toRemove, err))
		} else {
			removed = append(removed, toRemove)
		}
	}

	msg := "Role Change Report:\n\n"
	if len(errors) > 0 {
		msg = "Partial Role Change Report (Error giving or taking roles):\n\n"
	}

	allRoles, err := GuildRoles(s, cfg.GuildID)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting roles for role report", "error", err)

		return errors
	}

	rolesAdded := make([]string, len(added))
	for i, role := range added {
		for _, v := range allRoles {
			if v.ID == role {
				rolesAdded[i] = v.Name
			}
		}
	}

	rolesRemoved := make([]string, len(removed))
	for i, role := range removed {
		for _, v := range allRoles {
			if v.ID == role {
				rolesRemoved[i] = v.Name
			}
		}
	}

	_, err = ChannelMessageSend(s,
		"1059182797476077588",
		fmt.Sprintf(
			"%s\n\n%s - Added: %s\n%s - Removed: %s\n\nCause: %s at %s",
			msg,
			GetMemberName(member),
			strings.Join(rolesAdded, ", "),
			GetMemberName(member),
			strings.Join(rolesRemoved, ", "),
			reason,
			time.Now().Format(time.RFC3339),
		),
	)
	if err != nil {
		slog.ErrorContext(ctx, "Error sending role change report message", "error", err)
	}

	return errors
}

func ProcessStudentAssignment(
	ctx context.Context,
	s *discordgo.Session,
	cfg models.Config,
	studentID string,
	instructorCID int,
	added bool,
) {
	instructorRegex := regexp.MustCompile(`cid:(\d+)\s+id:(\d+)$`)

	member, err := GuildMember(s, cfg.GetGuildID(), studentID)
	if err != nil {
		slog.ErrorContext(ctx, "Error getting student", "error", err)

		return
	}

	if member == nil {
		slog.InfoContext(ctx, "Student not found")

		sendTAFailureMessage(ctx, s, studentID, "Member not found")

		return
	}

	allRoles, err := s.GuildRoles(cfg.GetGuildID())
	if err != nil {
		slog.ErrorContext(ctx, "Error getting guild roles", "error", err)

		sendTAFailureMessage(ctx, s, GetMemberName(member), "Unable to retrieve roles")

		return
	}

	addConfirmed := false
	matched := false

	for _, role := range allRoles {
		if role.Name == "In Training" {
			if added {
				err = GuildMemberRoleAdd(s, cfg.GetGuildID(), studentID, role.ID)
				if err != nil {
					slog.ErrorContext(ctx, "Error adding 'In Training' role",
						"member", GetMemberName(member),
						"error", err,
					)

					sendTAFailureMessage(
						ctx,
						s,
						GetMemberName(member),
						"Failed to assign In Training role",
					)
				}
			} else {
				err = GuildMemberRoleRemove(s, cfg.GetGuildID(), studentID, role.ID)
				if err != nil {
					slog.ErrorContext(ctx, "Error removing 'In Training' role",
						"member", GetMemberName(member),
						"error", err,
					)

					sendTAFailureMessage(
						ctx,
						s,
						GetMemberName(member),
						"Failed to remove In Training role",
					)
				}
			}

			continue
		}

		// Check to see if the role is the instructor's channel role.
		if !strings.HasSuffix(role.Name, fmt.Sprintf("Student (%d)", instructorCID)) {
			continue
		}

		matched = true

		// Student needs to be added to the instructor's role.
		if added {
			if slices.Contains(member.Roles, role.ID) {
				slog.InfoContext(ctx, "Member already has role",
					"member", GetMemberName(member),
					"role", role.Name,
				)

				continue
			}

			err = GuildMemberRoleAdd(s, cfg.GetGuildID(), studentID, role.ID)
			if err != nil {
				slog.ErrorContext(ctx, "Error adding student role",
					"member", GetMemberName(member),
					"error", err,
				)

				sendTAFailureMessage(
					ctx,
					s,
					GetMemberName(member),
					"Failed to assign instructor's Student role",
				)

				continue
			}

			slog.InfoContext(ctx, "Added role to member",
				"role", role.Name,
				"member", GetMemberName(member),
			)

			addConfirmed = true

			continue
		}

		if !slices.Contains(member.Roles, role.ID) {
			slog.InfoContext(ctx, "No student role to remove for member",
				"member", GetMemberName(member),
			)

			sendTAFailureMessage(ctx, s, GetMemberName(member), "No instructor's Student role to remove")

			continue
		}

		err = GuildMemberRoleRemove(s, cfg.GetGuildID(), studentID, role.ID)
		if err != nil {
			slog.ErrorContext(ctx, "Error removing role",
				"role", role.Name,
				"member", GetMemberName(member),
				"error", err,
			)

			sendTAFailureMessage(ctx, s, GetMemberName(member), "Failed to remove role "+role.Name)
		}

		continue
	}

	if !matched {
		slog.InfoContext(ctx, "Did not find role to modify on student",
			"member", GetMemberName(member),
		)
	}

	if !addConfirmed {
		return
	}

	channels, err := s.GuildChannels(cfg.GetGuildID())
	if err != nil {
		slog.ErrorContext(ctx, "Error getting guild channels", "error", err)

		return
	}

	for _, channel := range channels {
		matches := instructorRegex.FindStringSubmatch(channel.Topic)

		if len(matches) < 3 || strconv.Itoa(instructorCID) != matches[1] {
			continue
		}

		_, err = ChannelMessageSendComplex(s, channel.ID, &discordgo.MessageSend{
			Content: fmt.Sprintf(
				"<@%s> Welcome to <#%s>! Feel free to post your availability and coordinate training sessions with <@%s> in this channel."+
					"\n\nAs a reminder, you must complete two (2) training sessions per calendar month to remain in the training program. "+
					"The training requirement does not apply to you for this current month."+
					"\n\n**Please post your availability within the next 48 hours, covering the next 1-2 weeks.** "+
					"Otherwise your training spot may be given to the next person in line.",
				studentID,
				channel.ID,
				matches[2],
			),
		})
		if err != nil {
			slog.ErrorContext(ctx, "Error sending welcome message",
				"member", GetMemberName(member),
				"error", err,
			)
		}
	}
}

func sendTAFailureMessage(ctx context.Context, s *discordgo.Session, name, reason string) {
	_, err := ChannelMessageSend(
		s,
		"",
		fmt.Sprintf(
			"<@&1215950778120933467> Automatic training role sync failure for %s: %s",
			name,
			reason,
		),
	)
	if err != nil {
		slog.ErrorContext(ctx, "Error sending TA failure message", "error", err)
	}
}
