package bot

import (
	"bytes"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"time"

	"aerobot/internal/gamedata"
	"aerobot/internal/models"

	"github.com/bwmarrin/discordgo"
)

const (
	// automaticGriefLookupRadius is the search radius used for griefing tickets.
	automaticGriefLookupRadius = 5
	// automaticGriefLookupPerPage caps how many events are written to one report.
	automaticGriefLookupPerPage = 500
)

// runAutomaticTicketQueries performs the plugin lookups associated with a ticket
// category. It is intended to run in the background after the ticket summary has
// been posted.
func (b *Bot) runAutomaticTicketQueries(s *discordgo.Session, ticket *models.Ticket) {
	if ticket == nil || ticket.ChannelID == "" {
		return
	}

	switch models.TicketCategory(ticket.Category) {
	case models.CategoryGriefing:
		b.sendAutomaticGriefLoggerReport(s, ticket)
	case models.CategoryAppeal:
		b.sendAutomaticLibertyBansHistory(s, ticket)
	}
}

func (b *Bot) sendAutomaticGriefLoggerReport(s *discordgo.Session, ticket *models.Ticket) {
	if b.griefDB == nil {
		sendAutomaticChannelMessage(s, ticket.ChannelID,
			"⚠️ Automatic GriefLogger lookup is unavailable because the GriefLogger database is not configured.")
		return
	}

	x, y, z, ok := parseCoordinateTriplet(ticket.CategoryDetails)
	if !ok {
		sendAutomaticChannelMessage(s, ticket.ChannelID,
			"⚠️ Automatic GriefLogger lookup was skipped because this ticket does not contain three valid coordinates (X, Y and Z).")
		return
	}

	result, err := b.griefDB.Lookup(automaticGriefLookupFilter(x, y, z), 1, automaticGriefLookupPerPage)
	if err != nil {
		log.Printf("[Error] Automatic GriefLogger lookup failed for ticket #%d: %v", ticket.ID, err)
		sendAutomaticChannelMessage(s, ticket.ChannelID,
			"❌ Automatic GriefLogger lookup failed. Staff can retry with `/lookup`.")
		return
	}

	report := buildGriefLookupReport(ticket, x, y, z, result)
	filename := fmt.Sprintf("grieflogger-ticket-%04d.md", ticket.ID)
	content := fmt.Sprintf(
		"🔎 **Automatic GriefLogger scan** around `%d, %d, %d` (radius %d) for block breaks and removed items. %s",
		x, y, z, automaticGriefLookupRadius, griefResultSummary(result),
	)

	if _, err := s.ChannelMessageSendComplex(ticket.ChannelID, &discordgo.MessageSend{
		Content: content,
		Files: []*discordgo.File{
			{
				Name:        filename,
				ContentType: "text/markdown",
				Reader:      bytes.NewReader(report),
			},
		},
	}); err != nil {
		log.Printf("[Error] Failed to send automatic GriefLogger report for ticket #%d: %v", ticket.ID, err)
	}
}

func (b *Bot) sendAutomaticLibertyBansHistory(s *discordgo.Session, ticket *models.Ticket) {
	if b.bansDB == nil {
		sendAutomaticChannelMessage(s, ticket.ChannelID,
			"⚠️ Automatic LibertyBans history is unavailable because the LibertyBans database is not configured.")
		return
	}

	result, err := b.bansDB.PlayerHistory(ticket.IngameNickname, 1, gamedata.HistoryPerPage)
	if err != nil {
		log.Printf("[Error] Automatic LibertyBans history failed for ticket #%d: %v", ticket.ID, err)
		sendAutomaticChannelMessage(s, ticket.ChannelID,
			"❌ Automatic LibertyBans history lookup failed. Staff can retry with `/history`.")
		return
	}

	content := fmt.Sprintf("⚖️ **Automatic LibertyBans history** for `%s`.", codeSafe(ticket.IngameNickname))
	if pages := historyPageCount(result); pages > 1 {
		content += fmt.Sprintf(
			" Showing page 1/%d; use `/history player:%s page:<number>` for the rest.",
			pages, codeSafe(ticket.IngameNickname),
		)
	}

	if _, err := s.ChannelMessageSendComplex(ticket.ChannelID, &discordgo.MessageSend{
		Content: content,
		Embeds:  []*discordgo.MessageEmbed{PunishmentHistoryEmbed(result)},
	}); err != nil {
		log.Printf("[Error] Failed to send automatic LibertyBans history for ticket #%d: %v", ticket.ID, err)
	}
}

func sendAutomaticChannelMessage(s *discordgo.Session, channelID, content string) {
	if _, err := s.ChannelMessageSend(channelID, content); err != nil {
		log.Printf("[Error] Failed to send automatic query notice in channel %s: %v", channelID, err)
	}
}

func automaticGriefLookupFilter(x, y, z int) gamedata.LookupFilter {
	return gamedata.LookupFilter{
		Actions:   []string{"break_block", "remove_item"},
		UseRadius: true,
		Radius:    automaticGriefLookupRadius,
		CenterX:   x,
		CenterY:   y,
		CenterZ:   z,
		HasCenter: true,
	}
}

// parseCoordinateTriplet extracts exactly three numeric coordinates from
// free-form form input. Decimal coordinates are floored to their block position.
func parseCoordinateTriplet(value string) (int, int, int, bool) {
	matches := coordinateNumberPattern.FindAllString(value, -1)
	if len(matches) != 3 {
		return 0, 0, 0, false
	}

	coordinates := [3]int{}
	for index, match := range matches {
		parsed, err := strconv.ParseFloat(match, 64)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return 0, 0, 0, false
		}
		coordinates[index] = int(math.Floor(parsed))
	}

	return coordinates[0], coordinates[1], coordinates[2], true
}

func griefResultSummary(result *gamedata.LookupResult) string {
	if result == nil || result.Total == 0 {
		return "No matching events were found."
	}
	return fmt.Sprintf("Found **%d** matching event(s).", result.Total)
}

func historyPageCount(result *gamedata.HistoryResult) int {
	if result == nil || result.Total <= 0 || result.PerPage <= 0 {
		return 1
	}
	return (result.Total + result.PerPage - 1) / result.PerPage
}

func buildGriefLookupReport(
	ticket *models.Ticket,
	x, y, z int,
	result *gamedata.LookupResult,
) []byte {
	ticketID := int64(0)
	nickname := "N/A"
	channelID := "N/A"
	category := "N/A"
	if ticket != nil {
		ticketID = ticket.ID
		channelID = ticket.ChannelID
		if strings.TrimSpace(ticket.IngameNickname) != "" {
			nickname = ticket.IngameNickname
		}
		if strings.TrimSpace(ticket.Category) != "" {
			category = ticket.Category
		}
	}

	generatedAt := time.Now().UTC().Format("2006-01-02 15:04:05")
	total := 0
	entries := []gamedata.LookupEntry(nil)
	if result != nil {
		total = result.Total
		entries = result.Entries
	}

	var sb strings.Builder
	sb.WriteString("# GriefLogger Automatic Lookup\n\n")
	sb.WriteString("## Ticket\n\n")
	sb.WriteString(fmt.Sprintf("- **Ticket:** #%d\n", ticketID))
	sb.WriteString(fmt.Sprintf("- **Channel:** %s\n", markdownCell(channelID)))
	sb.WriteString(fmt.Sprintf("- **Category:** %s\n", markdownCell(category)))
	sb.WriteString(fmt.Sprintf("- **Requester's Nickname:** %s\n", markdownCell(nickname)))
	sb.WriteString(fmt.Sprintf("- **Coordinates:** %d, %d, %d\n", x, y, z))
	sb.WriteString(fmt.Sprintf("- **Radius:** %d blocks\n", automaticGriefLookupRadius))
	sb.WriteString("- **Actions:** `break_block`, `remove_item`\n")
	sb.WriteString(fmt.Sprintf("- **Generated:** %s UTC\n\n", generatedAt))

	sb.WriteString("## Results\n\n")
	if total == 0 || len(entries) == 0 {
		sb.WriteString("No block breaks or item removals were found within the configured radius.\n")
		return []byte(sb.String())
	}

	sb.WriteString(fmt.Sprintf("**%d matching event(s).**\n\n", total))
	sb.WriteString("| Time (UTC) | Player | Action | Target | Qty | Coordinates | World |\n")
	sb.WriteString("| :--- | :--- | :--- | :--- | ---: | :--- | :--- |\n")
	for _, entry := range entries {
		target := entry.Target
		if target == "" {
			target = "—"
		}
		quantity := "—"
		if entry.Amount > 0 {
			quantity = strconv.Itoa(entry.Amount)
		}
		world := entry.Level
		if world == "" {
			world = "—"
		}

		sb.WriteString(fmt.Sprintf(
			"| %s | %s | `%s` | %s | %s | %d, %d, %d | %s |\n",
			entry.Time.UTC().Format("2006-01-02 15:04:05"),
			markdownCell(entry.User),
			markdownCell(entry.Action),
			markdownCell(target),
			quantity,
			entry.X, entry.Y, entry.Z,
			markdownCell(world),
		))
	}

	if total > len(entries) {
		sb.WriteString(fmt.Sprintf(
			"\n> Showing the first %d of %d matching events. Narrow the search with `/lookup` if needed.\n",
			len(entries), total,
		))
	}

	return []byte(sb.String())
}

// markdownCell keeps database/form text from breaking Markdown tables or
// introducing unexpected line breaks in the generated report.
func markdownCell(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, "|", `\|`)
	value = strings.ReplaceAll(value, "`", "'")
	value = strings.ReplaceAll(value, "\r", " ")
	value = strings.ReplaceAll(value, "\n", " ")
	return strings.TrimSpace(value)
}
