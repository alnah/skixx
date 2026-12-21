package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/alnah/skixx/internal/content"
	"github.com/alnah/skixx/internal/websearch"
)

// searchFlags holds the provider filters and pagination of one group search
// command. Freshness stays empty unless the group exposes the filter. Strict
// filters returned items to those whose combined title and text carry every
// query term; it stays off by default and never changes the provider query.
type searchFlags struct {
	Country    string
	Language   string
	SafeSearch string
	Freshness  string
	Offset     int
	Strict     bool
}

// searchOffsetMin and searchOffsetMax bound --offset to the Brave pagination
// window. Offsets outside the inclusive range fail before any provider call.
const (
	searchOffsetMin = 0
	searchOffsetMax = 9
)

// searchOffsetFlagDescription documents the --offset window in help and schema
// output; the rejection message reuses the same bounds.
var searchOffsetFlagDescription = fmt.Sprintf(
	"search result offset (%d through %d)",
	searchOffsetMin,
	searchOffsetMax,
)

// validateSearchQuery rejects an empty or blank positional query before any
// provider call, so an agent gets invalid arguments instead of a provider error.
func validateSearchQuery(query string) error {
	if strings.TrimSpace(query) == "" {
		return errors.New("search query must be non-empty")
	}

	return nil
}

// validateSearchOffset rejects an offset outside the inclusive Brave pagination
// window and names the accepted bounds.
func validateSearchOffset(offset int) error {
	if offset < searchOffsetMin || offset > searchOffsetMax {
		return fmt.Errorf(
			"invalid --offset value %d: accepted values are %d through %d",
			offset,
			searchOffsetMin,
			searchOffsetMax,
		)
	}

	return nil
}

// validateSearchInput validates one search call before any provider work. It
// checks the positional query, the offset, then the closed-set flags, and
// canonicalizes language, safe search, and freshness in place so only accepted
// lowercase values reach the provider. Country keeps the caller's spelling.
// freshness is nil for groups that expose no freshness filter.
func validateSearchInput(query string, options *searchFlags, freshness *enumFlag) error {
	if err := validateSearchQuery(query); err != nil {
		return err
	}
	if err := validateSearchOffset(options.Offset); err != nil {
		return err
	}
	language, err := searchLanguageFlag.canonical(options.Language)
	if err != nil {
		return err
	}
	options.Language = language
	err = searchCountryFlag.accept(options.Country)
	if err != nil {
		return err
	}
	safeSearch, err := searchSafeSearchFlag.canonical(options.SafeSearch)
	if err != nil {
		return err
	}
	options.SafeSearch = safeSearch
	if freshness == nil {
		return nil
	}
	freshnessValue, err := freshness.canonical(options.Freshness)
	if err != nil {
		return err
	}
	options.Freshness = freshnessValue

	return nil
}

// searchGroup describes one discovery search group: its help text, the
// optional capabilities it exposes, and the provider call behind its search
// command.
type searchGroup struct {
	name           string
	groupSummary   string
	commandSummary string
	description    string
	withFetch      bool      // withFetch adds the web fetch command to the group.
	freshness      *enumFlag // freshness is the optional --freshness filter; nil hides it.
	search         func(context.Context, websearch.Options) (content.Pack, error)
}

// addSearchCommands adds the web, image, and video search groups to root, with
// the web fetch command attached to the web group.
func addSearchCommands(root *cobra.Command, rootOptions *rootFlags, deps *Dependencies, catalog *Catalog) {
	for _, group := range newSearchGroups(deps) {
		groupCommand := newCommandGroup(group.name, group.groupSummary)
		groupCommand.AddCommand(newSearchCommand(group, rootOptions, catalog))
		if group.withFetch {
			addFetchCommand(groupCommand, rootOptions, deps, catalog)
		}
		root.AddCommand(groupCommand)
	}
}

// newSearchGroups returns the web, image, and video search groups in root help order.
func newSearchGroups(deps *Dependencies) []searchGroup {
	return []searchGroup{
		{
			name:           "web",
			groupSummary:   "Search and fetch web content",
			commandSummary: "Search the web",
			description:    "Search a web provider and return ranked page results.",
			withFetch:      true,
			freshness:      &searchFreshnessFlag,
			search: func(ctx context.Context, options websearch.Options) (content.Pack, error) {
				return deps.WebSearch.SearchWeb(ctx, options)
			},
		},
		{
			name:           "images",
			groupSummary:   "Search images",
			commandSummary: "Search images",
			description:    "Search an image provider and return ranked image results.",
			search: func(ctx context.Context, options websearch.Options) (content.Pack, error) {
				return deps.WebSearch.SearchImages(ctx, options)
			},
		},
		{
			name:           "videos",
			groupSummary:   "Search videos",
			commandSummary: "Search videos",
			description:    "Search a video provider and return ranked video results.",
			search: func(ctx context.Context, options websearch.Options) (content.Pack, error) {
				return deps.WebSearch.SearchVideos(ctx, options)
			},
		},
	}
}

// newSearchCommand builds one group search command that routes websearch options
// and renders the provider content pack.
func newSearchCommand(group searchGroup, rootOptions *rootFlags, catalog *Catalog) *cobra.Command {
	options := searchFlags{}
	command := &cobra.Command{
		Use:   "search <query>",
		Short: group.commandSummary,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 {
				return newInvalidArgumentsError(fmt.Errorf("%s search accepts exactly one query", group.name))
			}
			if err := validateSearchInput(args[0], &options, group.freshness); err != nil {
				return newInvalidArgumentsError(err)
			}
			ctx, cancel := commandContext(cmd, rootOptions)
			defer cancel()

			pack, err := group.search(ctx, websearch.Options{
				Query:      args[0],
				Count:      rootOptions.effectiveLimit(),
				Country:    options.Country,
				Language:   options.Language,
				SafeSearch: options.SafeSearch,
				Freshness:  options.Freshness,
				Offset:     options.Offset,
				Strict:     options.Strict,
			})
			if err != nil {
				return fmt.Errorf("%s search: %w", group.name, err)
			}
			pack = annotateSearchRelevance(pack, args[0])
			return renderDiscoveryResult(cmd, rootOptions, pack)
		},
	}
	command.Flags().StringVar(&options.Country, "country", "", searchCountryFlag.label)
	command.Flags().StringVar(&options.Language, "lang", "", searchLanguageFlag.label)
	command.Flags().StringVar(&options.SafeSearch, searchSafeSearchFlag.name, "", searchSafeSearchFlag.description())
	if group.freshness != nil {
		command.Flags().StringVar(
			&options.Freshness,
			group.freshness.name,
			"",
			group.freshness.description(),
		)
	}
	command.Flags().IntVar(&options.Offset, "offset", searchOffsetMin, searchOffsetFlagDescription)
	command.Flags().BoolVar(
		&options.Strict,
		"strict",
		false,
		searchStrictFlagDescription,
	)

	attachCommandSpec(catalog, command, newSearchCommandSpec(group))
	return command
}

// newSearchCommandSpec describes one group search command in the catalog.
func newSearchCommandSpec(group searchGroup) CommandSpec {
	flags := []FlagSpec{
		{Name: "country", Type: "string", Description: searchCountryFlag.label},
		{Name: "lang", Type: "string", Description: searchLanguageFlag.label},
		{Name: searchSafeSearchFlag.name, Type: "string", Description: searchSafeSearchFlag.description()},
	}
	if group.freshness != nil {
		flags = append(flags, FlagSpec{
			Name:        group.freshness.name,
			Type:        "string",
			Description: group.freshness.description(),
		})
	}
	flags = append(flags, FlagSpec{Name: "offset", Type: "int", Description: searchOffsetFlagDescription})
	flags = append(flags, FlagSpec{
		Name:        "strict",
		Type:        "bool",
		Description: searchStrictFlagDescription,
	})

	return CommandSpec{
		ID:           CommandID(group.name + ".search"),
		Path:         []string{group.name, "search"},
		Summary:      group.commandSummary,
		Description:  group.description,
		Usage:        "skixx " + group.name + " search <query> [flags]",
		Examples:     []string{"skixx " + group.name + " search \"skixx\""},
		Effects:      []Effect{EffectRemoteRead},
		Idempotent:   true,
		OutputKind:   OutputJSON,
		OutputSchema: "content_pack",
		InputSchema: json.RawMessage(
			`{"type":"object","properties":{"query":{"type":"string"}},"required":["query"]}`,
		),
		Flags:     flags,
		ExitCodes: standardExitCodes(),
	}
}

// annotateSearchRelevance appends low_relevance to a search pack when no item
// carries every query term, keeping existing warnings and every provider item.
// An empty result is left to no_results, so the two warnings never overlap.
func annotateSearchRelevance(pack content.Pack, query string) content.Pack {
	warning := websearch.LowRelevanceWarning(pack.Items, query)
	if warning == "" {
		return pack
	}
	pack.Warnings = mergeWarnings(pack.Warnings, []content.Warning{warning})

	return pack
}
