package bot

import (
	"fmt"
	"strings"
	"time"

	"aerobot/internal/gamedata"

	"github.com/bwmarrin/discordgo"
)

// LookupResultEmbed renders one page of GriefLogger lookup results.
func LookupResultEmbed(rawFilters string, result *gamedata.LookupResult) *discordgo.MessageEmbed {
	embed := &discordgo.MessageEmbed{
		Title:     "🔎 GriefLogger Lookup",
		Color:     ColorPrimary,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	}

	pages := 1
	if result.Total > 0 && result.PerPage > 0 {
		pages = (result.Total + result.PerPage - 1) / result.PerPage
	}
	page := result.Page
	if page < 1 {
		page = 1
	}

	if result.Total == 0 || len(result.Entries) == 0 {
		embed.Description = fmt.Sprintf(
			"No log entries matched these filters.\n\n**Filters:** `%s`",
			truncateText(discordEscape(rawFilters), 300),
		)
	} else {
		lines := make([]string, 0, len(result.Entries))
		for _, entry := range result.Entries {
			lines = append(lines, formatLookupEntry(entry))
		}
		embed.Description = strings.Join(lines, "\n")
	}

	embed.Footer = &discordgo.MessageEmbedFooter{
		Text: truncateText(fmt.Sprintf(
			"Filters: %s • Page %d/%d • %d result(s)",
			rawFilters, page, pages, result.Total,
		), 2048),
	}

	return embed
}

// PunishmentHistoryEmbed renders one page of a player's LibertyBans history.
func PunishmentHistoryEmbed(result *gamedata.HistoryResult) *discordgo.MessageEmbed {
	embed := &discordgo.MessageEmbed{
		Title:     "⚖️ Punishment History — " + discordEscape(result.Player),
		Color:     ColorPrimary,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	}

	if !result.Found {
		embed.Color = ColorWarning
		embed.Description = fmt.Sprintf(
			"No LibertyBans player named `%s` was found.\nNicknames and old aliases stored in `libertybans_names` are supported.",
			codeSafe(result.Player),
		)
		embed.Footer = &discordgo.MessageEmbedFooter{Text: "LibertyBans"}
		return embed
	}

	pages := 1
	if result.Total > 0 && result.PerPage > 0 {
		pages = (result.Total + result.PerPage - 1) / result.PerPage
	}
	page := result.Page
	if page < 1 {
		page = 1
	}

	if result.Total == 0 || len(result.Punishments) == 0 {
		embed.Description = fmt.Sprintf(
			"No punishments found for `%s` (`%s`).",
			codeSafe(result.Player), result.PlayerUUID,
		)
	} else {
		embed.Description = fmt.Sprintf(
			"**%d** punishment(s) on record for `%s` (`%s`).",
			result.Total, codeSafe(result.Player), result.PlayerUUID,
		)
		for _, punishment := range result.Punishments {
			status := punishmentStatus(punishment)
			embed.Fields = append(embed.Fields, &discordgo.MessageEmbedField{
				Name:   fmt.Sprintf("#%d • %s • %s", punishment.ID, punishment.TypeName, status),
				Value:  punishmentDetails(punishment),
				Inline: false,
			})
		}
	}

	footer := fmt.Sprintf("Page %d/%d • %d punishment(s)", page, pages, result.Total)
	if result.PlayerUUID != "" {
		footer = "UUID: " + result.PlayerUUID + " • " + footer
	}
	embed.Footer = &discordgo.MessageEmbedFooter{Text: footer}

	return embed
}

func formatLookupEntry(entry gamedata.LookupEntry) string {
	timestamp := fmt.Sprintf("<t:%d:f>", entry.Time.Unix())
	actor := "**" + discordEscape(entry.User) + "**"

	var body string
	switch entry.Action {
	case "chat":
		body = fmt.Sprintf("%s said: \"%s\"", actor, truncateText(discordEscape(entry.Detail), 120))
	case "command":
		body = fmt.Sprintf("%s ran `%s`", actor, truncateText(codeSafe(entry.Detail), 120))
	case "join":
		body = actor + " joined the server"
	case "quit":
		body = actor + " left the server"
	default:
		body = actor + " " + lookupActionPhrase(entry.Action)
		if entry.Target != "" {
			if entry.Amount > 1 {
				body += fmt.Sprintf(" **%dx** `%s`", entry.Amount, codeSafe(entry.Target))
			} else {
				body += fmt.Sprintf(" `%s`", codeSafe(entry.Target))
			}
		}
	}

	location := ""
	if entry.Action != "join" && entry.Action != "quit" {
		location = fmt.Sprintf(" at `%d, %d, %d`", entry.X, entry.Y, entry.Z)
	}
	if entry.Level != "" {
		location += " (" + codeSafe(entry.Level) + ")"
	}

	return timestamp + " " + body + location
}

func lookupActionPhrase(action string) string {
	switch action {
	case "break_block":
		return "broke"
	case "place_block":
		return "placed"
	case "interact_block":
		return "interacted with"
	case "kill_entity":
		return "killed"
	case "interact_entity":
		return "interacted with"
	case "remove_item":
		return "removed"
	case "add_item":
		return "added"
	case "drop_item":
		return "dropped"
	case "pickup_item":
		return "picked up"
	case "craft_item":
		return "crafted"
	case "break_item":
		return "broke"
	case "consume_item":
		return "consumed"
	case "throw_item":
		return "threw"
	case "shoot_item":
		return "shot"
	case "add_item_ender":
		return "stored in an ender chest:"
	case "remove_item_ender":
		return "took from an ender chest:"
	default:
		return strings.ReplaceAll(action, "_", " ")
	}
}

func punishmentStatus(punishment gamedata.Punishment) string {
	if punishment.TypeName == "KICK" {
		return "Logged"
	}
	if punishment.Permanent {
		return "Active (permanent)"
	}
	if punishment.Active {
		return "Active"
	}
	return "Expired"
}

func punishmentDetails(punishment gamedata.Punishment) string {
	lines := []string{
		"**Reason:** " + truncateText(discordEscape(punishment.Reason), 500),
		"**Staff:** " + discordEscape(punishment.Operator),
		fmt.Sprintf("**Issued:** <t:%d:f> (<t:%d:R>)", punishment.Start.Unix(), punishment.Start.Unix()),
	}

	switch {
	case punishment.TypeName == "KICK":
		lines = append(lines, "**Duration:** Instant")
	case punishment.Permanent:
		lines = append(lines, "**Duration:** Permanent")
	case punishment.Active:
		lines = append(lines, fmt.Sprintf("**Expires:** <t:%d:R>", punishment.End.Unix()))
	default:
		lines = append(lines, fmt.Sprintf("**Expired:** <t:%d:R> (duration %s)", punishment.End.Unix(), humanDuration(punishment.End.Sub(punishment.Start))))
	}

	lines = append(lines, "**Scope:** "+discordEscape(punishment.Scope))
	return strings.Join(lines, "\n")
}

func humanDuration(duration time.Duration) string {
	if duration <= 0 {
		return "0s"
	}

	days := int(duration.Hours()) / 24
	hours := int(duration.Hours()) % 24
	minutes := int(duration.Minutes()) % 60
	seconds := int(duration.Seconds()) % 60

	var parts []string
	if days > 0 {
		parts = append(parts, fmt.Sprintf("%dd", days))
	}
	if hours > 0 {
		parts = append(parts, fmt.Sprintf("%dh", hours))
	}
	if minutes > 0 && days == 0 {
		parts = append(parts, fmt.Sprintf("%dm", minutes))
	}
	if seconds > 0 && days == 0 && hours == 0 {
		parts = append(parts, fmt.Sprintf("%ds", seconds))
	}
	if len(parts) == 0 {
		return "0s"
	}
	return strings.Join(parts, " ")
}

func codeSafe(value string) string {
	value = strings.ReplaceAll(value, "`", "'")
	value = strings.ReplaceAll(value, "\r", " ")
	value = strings.ReplaceAll(value, "\n", " ")
	return value
}

func discordEscape(value string) string {
	replacer := strings.NewReplacer(
		`\`, `\\`,
		"`", `\`+"`",
		"*", `\*`,
		"_", `\_`,
		"~", `\~`,
		"|", `\|`,
		">", `\>`,
	)
	return replacer.Replace(value)
}

func truncateText(value string, max int) string {
	if max <= 0 || len(value) <= max {
		return value
	}
	if max <= 3 {
		return value[:max]
	}
	return value[:max-3] + "..."
}
