package cli

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

// Experiment JSON exposes offerings and placements through variants and
// includes iteration even for drafts.
type experimentOutput struct {
	*api.Experiment
	Iteration  *api.ExperimentIteration `json:"iteration"`
	OfferingA  *struct{}                `json:"offering_a,omitempty"`
	OfferingB  *struct{}                `json:"offering_b,omitempty"`
	OfferingC  *struct{}                `json:"offering_c,omitempty"`
	OfferingD  *struct{}                `json:"offering_d,omitempty"`
	Placements *struct{}                `json:"placements,omitempty"`
}

func renderExperimentShow(rt *Runtime, experiment *api.Experiment) error {
	if rt.Globals.JSON {
		return rt.Out.Render(experimentOutput{Experiment: experiment, Iteration: experiment.Iteration})
	}

	variants := []output.CardLine{}
	for _, variant := range experiment.Variants {
		variants = append(variants, output.CardLine{Key: experimentVariantLabel(variant.Key, variant.IsControl), Value: experimentOfferingLabel(variant.Offering)})
	}

	audience := experimentAudienceLines(experiment)

	measurements := []output.CardLine{}
	if experiment.EnrollmentPercentage != nil {
		measurements = append(measurements, output.CardLine{Key: "Enrollment", Value: fmt.Sprintf("%d%%", *experiment.EnrollmentPercentage)})
	}
	if experiment.EnrollmentMode != nil {
		measurements = append(measurements, output.CardLine{Key: "Enrollment mode", Value: string(*experiment.EnrollmentMode)})
	}
	if experiment.ExperimentType != nil {
		measurements = append(measurements, output.CardLine{Key: "Type", Value: string(*experiment.ExperimentType)})
	}
	if experiment.PrimaryMetric != nil {
		measurements = append(measurements, output.CardLine{Key: "Primary metric", Value: *experiment.PrimaryMetric})
	}
	if len(experiment.SecondaryMetrics) > 0 {
		measurements = append(measurements, output.CardLine{Key: "Secondary metrics", Value: strings.Join(experiment.SecondaryMetrics, ", ")})
	}
	if experiment.ExperimentDurationSettings != nil {
		measurements = append(measurements, output.CardLine{Key: "Duration settings", Value: experimentDurationSummary(experiment.ExperimentDurationSettings)})
	}
	if experiment.Priority != nil {
		measurements = append(measurements, output.CardLine{Key: "Priority", Value: strconv.Itoa(*experiment.Priority)})
	}
	if experiment.Notes != nil && *experiment.Notes != "" {
		measurements = append(measurements, output.CardLine{Key: "Notes", Value: *experiment.Notes})
	}

	timeline := []output.CardLine{}
	type timelineEvent struct {
		name string
		at   int64
	}
	events := []timelineEvent{}
	for _, event := range []struct {
		name string
		at   *int64
	}{
		{"Started", experiment.StartedAt},
		{"Paused", experiment.PausedAt},
		{"Resumed", experiment.ResumedAt},
		{"Stopped", experiment.StoppedAt},
	} {
		if event.at != nil {
			events = append(events, timelineEvent{name: event.name, at: *event.at})
		}
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].at < events[j].at })
	for _, event := range events {
		timeline = append(timeline, output.CardLine{Key: event.name, Value: formatMillis(event.at)})
	}
	if experiment.TotalRunningTimeSeconds != nil {
		timeline = append(timeline, output.CardLine{Key: "Running time", Value: formatExperimentRunTime(*experiment.TotalRunningTimeSeconds)})
	}
	if len(timeline) == 0 {
		timeline = append(timeline, output.CardLine{Key: "Created", Value: formatMillis(experiment.CreatedAt)})
	}

	sections := []output.CardSection{
		{Heading: "Variants", Lines: variants},
		{Heading: "Audience", Lines: audience},
		{Heading: "Placements", Lines: experimentPlacementLines(experiment.Variants), Empty: "No placement overrides"},
		{Heading: "Setup", Lines: measurements},
		{Heading: "Timeline", Lines: timeline},
	}
	if experiment.Iteration != nil {
		sections = slices.Insert(sections, 0, output.CardSection{Heading: "Iteration", Lines: []output.CardLine{
			{Key: "Number", Value: experimentIterationNumberLabel(experiment.Iteration.IterationNumber, experiment.Iteration.IsCurrent)},
			{Key: "ID", Value: experiment.Iteration.ID},
			{Key: "Dates", Value: experimentIterationDates(experiment.Iteration)},
		}})
	}
	if len(experiment.Conflicts) > 0 {
		sections = append(sections, output.CardSection{Heading: "Conflicts", Lines: []output.CardLine{{Key: "Experiments", Value: experimentConflictsSummary(experiment.Conflicts)}}})
	}
	if err := rt.Out.RenderCard(output.Card{
		Title:    experiment.DisplayName,
		Subtitle: experiment.ID + " · " + string(experiment.Status),
		Sections: sections,
		Raw:      experiment,
	}); err != nil {
		return err
	}
	rt.Out.Hint("Use --json for the complete API response.")
	if iteration := experiment.Iteration; iteration != nil {
		switch {
		case !iteration.IsCurrent:
			rt.Out.Hint(fmt.Sprintf("Variants, audience, enrollment, and placements are from iteration %d. Remove --iteration to see the current iteration.", iteration.IterationNumber))
		case iteration.IterationNumber > 1:
			rt.Out.Hint("Each iteration has its own variants, audience, and results. " + iterationsCommand(experiment.ID) + " lists them.")
		}
	}
	return nil
}

func experimentIterationNumberLabel(number int, current bool) string {
	label := strconv.Itoa(number)
	if current {
		label += " (current)"
	}
	return label
}

func experimentIterationDates(iteration *api.ExperimentIteration) string {
	end := "now"
	if iteration.EndedAt != nil {
		end = formatMillis(*iteration.EndedAt)
	}
	return formatMillis(iteration.StartedAt) + " – " + end
}

func experimentVariantLabel(key string, isControl bool) string {
	if isControl {
		return "Control (" + key + ")"
	}
	return "Variant " + key
}

func experimentOfferingID(offering *api.OfferingSummary) string {
	if offering == nil {
		return "No offering"
	}
	return offering.ID
}

func experimentOfferingLabel(offering *api.OfferingSummary) string {
	label := experimentOfferingID(offering)
	if offering == nil {
		return label
	}
	if name := offering.DisplayName; name != "" {
		label += " (" + name + ")"
	}
	if paywallID := offering.PaywallID; paywallID != "" {
		label += " · paywall " + paywallID
	}
	return label
}

func experimentConditionLabel(condition api.ExperimentCondition) string {
	field := strings.ReplaceAll(condition.Field, "_", " ")
	if condition.Context != nil {
		field += " (" + fmt.Sprint(condition.Context) + ")"
	}
	value := fmt.Sprint(condition.Value)
	if values, ok := condition.Value.([]any); ok {
		parts := make([]string, len(values))
		for i, item := range values {
			parts[i] = fmt.Sprint(item)
		}
		value = strings.Join(parts, ", ")
	}
	return field + " " + condition.Operator + " " + value
}

func experimentConditionSummary(conditions []api.ExperimentCondition) string {
	parts := make([]string, len(conditions))
	for i, condition := range conditions {
		parts[i] = experimentConditionLabel(condition)
	}
	return strings.Join(parts, "; ")
}

func experimentPlacementLines(variants []api.ExperimentVariant) []output.CardLine {
	fallback := []string{}
	byPlacement := map[string][]string{}
	placementOrder := []string{}
	for _, variant := range variants {
		if variant.Placements == nil {
			continue
		}
		label := experimentVariantLabel(variant.Key, variant.IsControl)
		fallback = append(fallback, label+" "+experimentOfferingLabel(variant.Placements.FallbackOffering))
		for _, placement := range variant.Placements.PlacementOfferings {
			if _, seen := byPlacement[placement.PlacementIdentifier]; !seen {
				placementOrder = append(placementOrder, placement.PlacementIdentifier)
			}
			byPlacement[placement.PlacementIdentifier] = append(byPlacement[placement.PlacementIdentifier], label+" "+experimentOfferingLabel(placement.Offering))
		}
	}
	lines := []output.CardLine{}
	for _, identifier := range placementOrder {
		lines = append(lines, output.CardLine{Key: identifier, Value: strings.Join(byPlacement[identifier], " · ")})
	}
	// "All other cases" is the dashboard's name for the fallback offering.
	if len(fallback) > 0 {
		lines = append(lines, output.CardLine{Key: "All other cases", Value: strings.Join(fallback, " · ")})
	}
	return lines
}

func experimentDurationSummary(settings *api.ExperimentDurationSettings) string {
	parts := []string{}
	if settings.ConversionRatePercentage != nil {
		parts = append(parts, fmt.Sprintf("expected conversion %.2f%%", *settings.ConversionRatePercentage))
	}
	if settings.DailyEnrolledCustomers != nil {
		parts = append(parts, fmt.Sprintf("%d customers/day", *settings.DailyEnrolledCustomers))
	}
	if settings.MinimumDetectableEffectPercentage != nil {
		parts = append(parts, fmt.Sprintf("minimum effect %d%%", *settings.MinimumDetectableEffectPercentage))
	}
	if settings.ChanceToWinPercentage != nil {
		parts = append(parts, fmt.Sprintf("chance to win %d%%", *settings.ChanceToWinPercentage))
	}
	if len(parts) == 0 {
		return "Configured"
	}
	return strings.Join(parts, " · ")
}

func experimentConflictsSummary(conflicts []api.ExperimentConflict) string {
	parts := make([]string, len(conflicts))
	for i, conflict := range conflicts {
		id := conflict.ID
		parts[i] = conflict.DisplayName
		if parts[i] == "" {
			parts[i] = id
		} else if id != "" {
			parts[i] += " (" + id + ")"
		}
	}
	return strings.Join(parts, ", ")
}

func formatExperimentRunTime(seconds int) string {
	if seconds < 60 {
		return fmt.Sprintf("%ds", seconds)
	}
	days := seconds / 86400
	hours := seconds % 86400 / 3600
	minutes := seconds % 3600 / 60
	parts := []string{}
	if days > 0 {
		parts = append(parts, fmt.Sprintf("%dd", days))
	}
	if hours > 0 || days > 0 {
		parts = append(parts, fmt.Sprintf("%dh", hours))
	}
	if minutes > 0 || len(parts) == 0 {
		parts = append(parts, fmt.Sprintf("%dm", minutes))
	}
	return strings.Join(parts, " ")
}

// experimentAudienceLines describes who can enroll. Enrollment uses the pinned
// audience, a copy taken when enrollment started, so it comes before the saved
// audience the experiment points to.
func experimentAudienceLines(experiment *api.Experiment) []output.CardLine {
	audienceID := derefStr(experiment.AudienceID)
	if pinned := experiment.PinnedAudience; pinned != nil {
		lines := []output.CardLine{{Key: "Audience", Value: pinnedAudienceLabel(pinned)}}
		if rules, ok := pinned.ParsedRules(); ok {
			lines = append(lines, audienceRuleLines(rules)...)
		}
		// "Version" matches the dashboard's name for the pinned date.
		lines = append(lines, output.CardLine{Key: "Version", Value: formatMillis(int64(pinned.PinnedAt))})
		// Custom rules have a null name, and their audience_id is a hidden
		// audience that the user cannot look up.
		if audienceID != "" && pinned.Name != nil {
			lines = append(lines, output.CardLine{Key: "Saved audience", Value: audienceID})
		}
		return lines
	}
	if audienceID != "" {
		return []output.CardLine{{Key: "Audience", Value: audienceID}}
	}
	if len(experiment.TargetingConditions) == 0 {
		return []output.CardLine{{Key: "Audience", Value: "All eligible customers"}}
	}
	lines := make([]output.CardLine, len(experiment.TargetingConditions))
	for i, condition := range experiment.TargetingConditions {
		lines[i] = output.CardLine{Key: fmt.Sprintf("Condition %d", i+1), Value: experimentConditionLabel(condition)}
	}
	return lines
}
