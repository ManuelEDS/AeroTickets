package bot

import (
	"fmt"
	"log"

	"aerobot/internal/gamedata"

	"github.com/bwmarrin/discordgo"
)

func (b *Bot) cmdLookup(s *discordgo.Session, i *discordgo.InteractionCreate, options []*discordgo.ApplicationCommandInteractionDataOption) {
	if !b.isStaffInteraction(i) {
		respondEphemeral(s, i, "⚠️ Only configured staff can search the GriefLogger database.")
		return
	}
	if b.griefDB == nil {
		respondEphemeral(s, i, "❌ The GriefLogger database is not configured. Set `grieflogger_database_path` in `config.json`.")
		return
	}

	rawFilters, ok := stringOption(options, "filters")
	if !ok || rawFilters == "" {
		respondEphemeral(s, i, "⚠️ Provide at least one filter, for example: `user.Steve radius.50`.")
		return
	}

	filter, err := gamedata.ParseLookupFilters(rawFilters)
	if err != nil {
		respondEphemeral(s, i, fmt.Sprintf("❌ Invalid filters: %v", err))
		return
	}

	x, hasX := intOption(options, "x")
	y, hasY := intOption(options, "y")
	z, hasZ := intOption(options, "z")
	hasAnyCenter := hasX || hasY || hasZ
	hasCenter := hasX && hasY && hasZ

	if hasAnyCenter && !hasCenter {
		respondEphemeral(s, i, "⚠️ Provide all three coordinates (`x`, `y` and `z`) to define the search center.")
		return
	}
	if filter.UseRadius && !hasCenter {
		respondEphemeral(s, i, "⚠️ The `radius` filter needs a center. Provide the `x`, `y` and `z` options.")
		return
	}
	if hasCenter {
		filter.CenterX = int(x)
		filter.CenterY = int(y)
		filter.CenterZ = int(z)
		filter.HasCenter = true
	}

	if world, ok := stringOption(options, "world"); ok && world != "" {
		filter.World = world
	}

	page := 1
	if p, ok := intOption(options, "page"); ok && p > 0 {
		page = int(p)
	}

	result, err := b.griefDB.Lookup(filter, page, gamedata.LookupPerPage)
	if err != nil {
		log.Printf("[Error] GriefLogger lookup failed: %v", err)
		respondEphemeral(s, i, "❌ The lookup query failed. Check the bot logs for details.")
		return
	}

	respondEphemeralEmbed(s, i, LookupResultEmbed(rawFilters, result))
}

func (b *Bot) cmdHistory(s *discordgo.Session, i *discordgo.InteractionCreate, options []*discordgo.ApplicationCommandInteractionDataOption) {
	if !b.isStaffInteraction(i) {
		respondEphemeral(s, i, "⚠️ Only configured staff can view LibertyBans punishment history.")
		return
	}
	if b.bansDB == nil {
		respondEphemeral(s, i, "❌ The LibertyBans database is not configured. Set `libertybans_database_path` in `config.json`.")
		return
	}

	player, ok := stringOption(options, "player")
	if !ok || player == "" {
		respondEphemeral(s, i, "⚠️ Provide the player's Minecraft nickname.")
		return
	}

	page := 1
	if p, ok := intOption(options, "page"); ok && p > 0 {
		page = int(p)
	}

	result, err := b.bansDB.PlayerHistory(player, page, gamedata.HistoryPerPage)
	if err != nil {
		log.Printf("[Error] LibertyBans history lookup failed for %q: %v", player, err)
		respondEphemeral(s, i, "❌ The punishment history query failed. Check the bot logs for details.")
		return
	}

	respondEphemeralEmbed(s, i, PunishmentHistoryEmbed(result))
}

func respondEphemeralEmbed(s *discordgo.Session, i *discordgo.InteractionCreate, embed *discordgo.MessageEmbed) {
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
			Flags:  discordgo.MessageFlagsEphemeral,
		},
	}); err != nil {
		log.Printf("[Error] Failed to send embed interaction response: %v", err)
	}
}

func stringOption(options []*discordgo.ApplicationCommandInteractionDataOption, name string) (string, bool) {
	for _, option := range options {
		if option != nil && option.Name == name {
			return option.StringValue(), true
		}
	}
	return "", false
}

func intOption(options []*discordgo.ApplicationCommandInteractionDataOption, name string) (int64, bool) {
	for _, option := range options {
		if option != nil && option.Name == name {
			return option.IntValue(), true
		}
	}
	return 0, false
}
