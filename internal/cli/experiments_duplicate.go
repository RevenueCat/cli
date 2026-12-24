package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

func newExperimentsDuplicateCmd() *cobra.Command {
	var name, audienceID, primaryMetric string
	cmd := &cobra.Command{
		Annotations: withOperations(nil, "get-experiment", "create-experiment"),
		Use:         "duplicate [id]",
		Short:       "Copy an experiment into a new draft",
		Long:        "Copies an experiment's configuration into a new draft: the variants, enrollment, and placements of its current iteration, its saved audience, and its metrics. Results, status, timeline, and earlier iterations are not copied. The new draft does not enroll customers. --audience-id is required when the source's audience cannot be copied: it changed after the experiment pinned it, it was deleted, or the experiment uses custom rules or legacy conditions. Pass --audience-id to target a different audience, or --primary-metric to measure the copy with a different metric or to give one to a source that has none.",
		Example:     "  rc experiments duplicate exp123 --name 'New paywall test'\n  rc experiments duplicate exp123 --audience-id aud123\n  rc experiments duplicate exp123 --primary-metric initial_conversion_rate",
		Args:        cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("primary-metric") && primaryMetric == "" {
				return fmt.Errorf("--primary-metric cannot be empty")
			}
			trimmedAudienceID := strings.TrimSpace(audienceID)
			if cmd.Flags().Changed("audience-id") && trimmedAudienceID == "" {
				return fmt.Errorf("--audience-id cannot be empty")
			}
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			id, err := requireID(rt, argAt(args, 0), "experiment", func() ([]PickerItem, error) {
				return experimentPickerItems(cmd, client, projectID)
			})
			if err != nil {
				return err
			}
			source, err := client.Experiments.Get(cmd.Context(), projectID, id, api.ExperimentGetOptions{})
			if err != nil {
				return err
			}
			body, err := duplicateExperimentConfig(source, trimmedAudienceID)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("name") {
				if name == "" {
					return fmt.Errorf("--name cannot be empty")
				}
				body.DisplayName = name
			}
			if cmd.Flags().Changed("primary-metric") {
				body.PrimaryMetric = primaryMetric
			}
			if body.PrimaryMetric == "" {
				if !rt.CanPrompt() {
					return fmt.Errorf("experiment %s has no primary_metric, which a new experiment requires; pass --primary-metric", source.ID)
				}
				if body.PrimaryMetric, err = pickPrimaryMetric(rt); err != nil {
					return err
				}
			}
			// The dashboard draws a results section per metric, so a newly chosen
			// primary metric would show twice if it stayed a secondary metric too.
			if body.PrimaryMetric != derefStr(source.PrimaryMetric) {
				body.SecondaryMetrics = slices.DeleteFunc(body.SecondaryMetrics, func(metric string) bool {
					return metric == body.PrimaryMetric
				})
			}
			copy, err := client.Experiments.Create(cmd.Context(), projectID, body)
			if err != nil {
				return err
			}
			rt.Out.Success("Created draft experiment " + copy.ID)
			rt.Out.Hint("rc experiments start " + copy.ID)
			return renderExperimentShow(rt, copy)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "name for the new draft (default: Copy of <source name>)")
	cmd.Flags().StringVar(&audienceID, "audience-id", "", "audience for the new draft (default: the source's saved audience); rc audiences list shows the IDs")
	addPrimaryMetricFlag(cmd, &primaryMetric, "primary metric for the new draft (default: the source's primary metric); rc schema experiments create lists all values")
	return cmd
}

// duplicateExperimentConfig builds the create request for a copy of source.
// A non-empty audienceID replaces the audience of the source.
func duplicateExperimentConfig(source *api.Experiment, audienceID string) (api.ExperimentCreate, error) {
	variants, err := withConsecutiveVariantKeys(source)
	if err != nil {
		return api.ExperimentCreate{}, err
	}
	offeringIDs := map[string]string{}
	hasPlacements := false
	for _, variant := range variants {
		if variant.Offering != nil {
			offeringIDs[variant.Key] = variant.Offering.ID
		}
		hasPlacements = hasPlacements || variant.Placements != nil
	}
	if offeringIDs["a"] == "" || offeringIDs["b"] == "" || source.EnrollmentPercent == nil {
		return api.ExperimentCreate{}, fmt.Errorf("experiment %s lacks configuration needed to duplicate it", source.ID)
	}
	copyAudienceID := source.AudienceID
	switch {
	case audienceID != "":
		copyAudienceID = &audienceID
	// Copying without the conditions would silently widen the copy to every customer.
	case len(source.TargetingConditions) > 0 && source.AudienceID == nil:
		return api.ExperimentCreate{}, WithHint(
			fmt.Errorf("experiment %s targets with conditions, which can no longer be copied", source.ID),
			"Create an audience in the dashboard and pass --audience-id.",
		)
	// Create accepts only a saved audience, and custom rules have none.
	case source.AudienceRules != nil:
		return api.ExperimentCreate{}, WithHint(
			fmt.Errorf("experiment %s targets custom rules, which cannot be copied", source.ID),
			"Pass --audience-id with the ID of a new audience. "+newAudienceHint("audience_rules", source.ID),
		)
	// A pinned audience with no audience_id is an audience that no longer exists.
	// Copying without it would silently widen the copy to every customer.
	case source.PinnedAudience != nil && source.AudienceID == nil:
		return api.ExperimentCreate{}, WithHint(
			fmt.Errorf("experiment %s targets an audience that no longer exists", source.ID),
			"Pass --audience-id with the ID of a new audience. "+newAudienceHint("pinned_audience.rules", source.ID),
		)
	// The copy gets the current rules of the audience, not the pinned ones.
	case source.PinnedAudience != nil && source.PinnedAudience.RulesChanged != nil && *source.PinnedAudience.RulesChanged:
		return api.ExperimentCreate{}, WithHint(
			fmt.Errorf("audience %s changed after experiment %s pinned its rules", *source.AudienceID, source.ID),
			fmt.Sprintf("Pass --audience-id %s to use its current rules, or pass the ID of a new audience. ", *source.AudienceID)+newAudienceHint("pinned_audience.rules", source.ID),
		)
	}
	body := api.ExperimentCreate{
		DisplayName:          "Copy of " + source.DisplayName,
		EnrollmentPercentage: *source.EnrollmentPercent,
		OfferingAID:          offeringIDs["a"],
		OfferingBID:          offeringIDs["b"],
		Notes:                source.Notes,
		ExperimentType:       source.ExperimentType,
		PrimaryMetric:        derefStr(source.PrimaryMetric),
		SecondaryMetrics:     source.SecondaryMetrics,
		EnrollmentMode:       source.EnrollmentMode,
		AudienceID:           copyAudienceID,
	}
	if id, ok := offeringIDs["c"]; ok {
		body.OfferingCID = &id
	}
	if id, ok := offeringIDs["d"]; ok {
		body.OfferingDID = &id
	}
	if source.DurationSettings != nil {
		body.ExperimentDurationSettings, _ = json.Marshal(source.DurationSettings)
	}
	if hasPlacements {
		body.Placements, _ = json.Marshal(duplicatePlacementsConfig(variants))
		if err := validExperimentPlacements(body.Placements); err != nil {
			return api.ExperimentCreate{}, fmt.Errorf("experiment %s: %w", source.ID, err)
		}
	}
	return body, nil
}

func newAudienceHint(rulesField, experimentID string) string {
	return fmt.Sprintf("To create one with the same rules, run rc audiences create --config with a name and the %s from rc experiments show %s --json.", rulesField, experimentID)
}

// withConsecutiveVariantKeys renames the source's variants, in key order, to
// a, b, c, d, because creating an experiment takes only the a–d fields: a copy
// of a, b, d, e becomes a, b, c, d. Shorter keys sort first, so aa follows z.
func withConsecutiveVariantKeys(source *api.Experiment) ([]api.ExperimentVariant, error) {
	const keys = "abcd"
	if len(source.Variants) > len(keys) {
		return nil, fmt.Errorf("experiment %s has %d variants; duplicate supports at most %d", source.ID, len(source.Variants), len(keys))
	}
	variants := slices.Clone(source.Variants)
	slices.SortFunc(variants, func(x, y api.ExperimentVariant) int {
		return cmp.Or(cmp.Compare(len(x.Key), len(y.Key)), cmp.Compare(x.Key, y.Key))
	})
	for i := range variants {
		variants[i].Key = string(keys[i])
	}
	return variants, nil
}

// duplicatePlacementsConfig sends null for each empty fallback and placement
// cell of each variant. The API reads a missing cell as no offering too, but
// it may start to refuse missing cells to catch callers that forget a variant.
func duplicatePlacementsConfig(variants []api.ExperimentVariant) map[string]any {
	placements := map[string]any{}
	emptyRow := map[string]any{}
	for _, variant := range variants {
		emptyRow["offering_"+variant.Key+"_id"] = nil
	}
	rows := []map[string]any{}
	rowByPlacement := map[string]map[string]any{}
	for _, variant := range variants {
		fallbackKey := "fallback_offering_" + variant.Key + "_id"
		placements[fallbackKey] = nil
		if variant.Placements == nil {
			continue
		}
		if variant.Placements.FallbackOffering != nil {
			placements[fallbackKey] = variant.Placements.FallbackOffering.ID
		}
		for _, item := range variant.Placements.PlacementOfferings {
			row, seen := rowByPlacement[item.PlacementIdentifier]
			if !seen {
				row = maps.Clone(emptyRow)
				row["placement_identifier"] = item.PlacementIdentifier
				rowByPlacement[item.PlacementIdentifier] = row
				rows = append(rows, row)
			}
			if item.Offering != nil {
				row["offering_"+variant.Key+"_id"] = item.Offering.ID
			}
		}
	}
	placements["placement_offerings"] = rows
	return placements
}
