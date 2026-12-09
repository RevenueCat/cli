package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

func newExperimentsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "experiments",
		Short: "Run and analyze offering experiments",
		Long:  "Inspect experiments and their iterations, compare variant results, and manage the experiment lifecycle. When an experiment has a current iteration, commands show it unless --iteration selects another.",
	}
	cmd.AddCommand(
		newExperimentsListCmd(), newExperimentsShowCmd(), newExperimentsResultsCmd(), newExperimentsIterationsCmd(),
		newExperimentsCreateCmd(), newExperimentsDuplicateCmd(), newExperimentsUpdateCmd(), newExperimentsDeleteCmd(),
		newExperimentsStartCmd(), newExperimentsPauseCmd(), newExperimentsResumeCmd(), newExperimentsStopCmd(),
	)
	return cmd
}

func newExperimentsListCmd() *cobra.Command {
	var status, cursor string
	var limit int
	cmd := &cobra.Command{
		Use:     "list",
		Short:   "List experiments",
		Long:    "Returns one page of experiments. Variants and the ITERATION number are from each experiment's current iteration. Use --limit to set the page size and --cursor for the next page. JSON includes next_page.",
		Example: "  rc experiments list --status running\n  rc experiments list --cursor exp123 --json",
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			page, err := client.Experiments.List(cmd.Context(), projectID, api.ListExperimentsOptions{
				Status: status, ListOptions: api.ListOptions{Limit: limit, StartingAfter: cursor},
			})
			if err != nil {
				return err
			}
			seen := map[string]bool{}
			keys := []string{}
			for _, experiment := range page.Items {
				for _, variant := range experiment.Variants {
					if !variant.IsControl && !seen[variant.Key] {
						seen[variant.Key] = true
						keys = append(keys, variant.Key)
					}
				}
			}
			// Keys of different experiments are unrelated. Sort only for stable display.
			sort.Strings(keys)
			columns := []string{"ID", "NAME", "STATUS", "ITERATION", "CONTROL"}
			for _, key := range keys {
				columns = append(columns, "VARIANT "+key)
			}
			rows := make([][]string, 0, len(page.Items))
			for _, experiment := range page.Items {
				control := ""
				offeringByKey := map[string]string{}
				for _, variant := range experiment.Variants {
					offering := experimentOfferingID(variant.Offering)
					if variant.IsControl {
						control = offering
					} else {
						offeringByKey[variant.Key] = offering
					}
				}
				iteration := ""
				switch {
				case experiment.Iteration != nil:
					iteration = strconv.Itoa(experiment.Iteration.IterationNumber)
				case experiment.Status != "draft":
					iteration = "—"
				}
				row := []string{experiment.ID, experiment.DisplayName, string(experiment.Status), iteration, control}
				for _, key := range keys {
					row = append(row, offeringByKey[key])
				}
				rows = append(rows, row)
			}
			if err := rt.Out.RenderTable(output.Table{
				Columns: columns,
				Rows:    rows, Raw: mapPageOutput(page, func(experiment *api.Experiment) experimentOutput {
					return experimentOutput{Experiment: experiment, Iteration: experiment.Iteration}
				}),
			}); err != nil {
				return err
			}
			hintMoreResults(rt, page)
			return nil
		},
	}
	cmd.Flags().StringVar(&status, "status", "", "filter by draft, running, paused, or stopped")
	cmd.Flags().IntVar(&limit, "limit", 20, "maximum experiments to return (1–100)")
	cmd.Flags().StringVar(&cursor, "cursor", "", "item ID to start after (pagination)")
	return cmd
}

func experimentPickerItems(cmd *cobra.Command, client *api.Client, projectID string) ([]PickerItem, error) {
	page, err := client.Experiments.ListAll(cmd.Context(), projectID)
	if err != nil {
		return nil, err
	}
	items := []PickerItem{}
	for _, experiment := range page.Items {
		items = append(items, PickerItem{ID: experiment.ID, Label: fmt.Sprintf("%s  (%s)", experiment.DisplayName, experiment.Status)})
	}
	return items, nil
}

func newExperimentsShowCmd() *cobra.Command {
	var iterationID string
	cmd := &cobra.Command{
		Use:     "show [id]",
		Short:   "Show an experiment",
		Long:    "Shows an experiment. Its variants, audience, enrollment, and placements are from the current iteration, if the experiment has one. Use --iteration with an ID from rc experiments iterations to show an earlier iteration.",
		Example: "  rc experiments show exp123 --json\n  rc experiments show exp123 --iteration expiter123",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			var err error
			iterationID, err = experimentIterationID(cmd, iterationID)
			if err != nil {
				return err
			}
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
			experiment, err := client.Experiments.Get(cmd.Context(), projectID, id, api.ExperimentGetOptions{IterationID: iterationID, ExpandPaywalls: true})
			var apiErr *api.APIError
			if errors.As(err, &apiErr) && apiErr.Status == http.StatusForbidden {
				experiment, err = client.Experiments.Get(cmd.Context(), projectID, id, api.ExperimentGetOptions{IterationID: iterationID})
				if err == nil {
					rt.Out.AlwaysWarn("Paywall details are unavailable; they require project_configuration:offerings:read permission.")
				}
			}
			if err != nil {
				return withIterationNotFoundHint(err, id, iterationID)
			}
			return renderExperimentShow(rt, experiment)
		},
	}
	cmd.Flags().StringVar(&iterationID, "iteration", "", iterationFlagUsage)
	return cmd
}

const iterationFlagUsage = "iteration ID from rc experiments iterations (default: the current iteration)"

func withIterationNotFoundHint(err error, experimentID, iterationID string) error {
	if iterationID == "" || !api.IsNotFound(err) {
		return err
	}
	return WithHint(err, "Check the experiment ID with rc experiments list, then list its iteration IDs with "+iterationsCommand(experimentID)+".")
}

func iterationsCommand(experimentID string) string {
	return "rc experiments iterations " + output.SanitizeLine(experimentID)
}

func experimentIterationID(cmd *cobra.Command, value string) (string, error) {
	value = strings.TrimSpace(value)
	if cmd.Flags().Changed("iteration") && value == "" {
		return "", fmt.Errorf("--iteration cannot be empty")
	}
	return value, nil
}

func newExperimentsResultsCmd() *cobra.Command {
	var opts api.ExperimentResultsOptions
	cmd := &cobra.Command{
		Use:     "results [id]",
		Short:   "Compare experiment variants and metrics",
		Long:    "Shows the results of the current iteration, or of the iteration that --iteration selects (IDs from rc experiments iterations). Each iteration has its own results. For an experiment without iterations, the results cover all enrollments. Human output shows total-segment metrics; use --json for all sections, product segments, and statistics.",
		Example: "  rc experiments results exp123\n  rc experiments results exp123 --iteration expiter123 --json",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			platform, knownPlatform := experimentResultsPlatform(opts.Platform)
			opts.Platform = platform
			if !knownPlatform {
				rt.Out.AlwaysWarn(fmt.Sprintf("Unknown platform %q; sending it as provided. Results may be empty.", platform))
			}
			var err error
			opts.ExposureStatus, err = experimentExposureStatus(opts.ExposureStatus)
			if err != nil {
				return err
			}
			opts.Country = strings.ToUpper(strings.TrimSpace(opts.Country))
			opts.Currency = strings.ToUpper(strings.TrimSpace(opts.Currency))
			opts.IterationID, err = experimentIterationID(cmd, opts.IterationID)
			if err != nil {
				return err
			}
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
			results, err := client.Experiments.Results(cmd.Context(), projectID, id, opts)
			if err != nil {
				return withIterationNotFoundHint(err, id, opts.IterationID)
			}
			if rt.Globals.JSON {
				return rt.Out.Render(results)
			}
			rt.Out.Title("Experiment results")
			if opts.Platform != "" {
				rt.Out.Field("Platform", opts.Platform)
			}
			if opts.Country != "" {
				rt.Out.Field("Country", opts.Country)
			}
			if opts.ExposureStatus != "" {
				rt.Out.Field("Exposure", opts.ExposureStatus)
			}
			return renderExperimentResults(rt, id, results)
		},
	}
	cmd.Flags().StringVar(&opts.Platform, "platform", "", "filter by iOS, Android, macOS, tvOS, watchOS, visionOS, Amazon, Roku, or Web (case-insensitive; app_store/play_store aliases); other values pass through with a warning")
	cmd.Flags().StringVar(&opts.Country, "country", "", "filter by ISO country code (for example, US)")
	cmd.Flags().StringVar(&opts.ExposureStatus, "exposure-status", "", "filter by exposed or not_exposed; omit for all enrolled customers")
	cmd.Flags().StringVar(&opts.Currency, "currency", "", "display currency for monetary metrics")
	cmd.Flags().StringVar(&opts.IterationID, "iteration", "", iterationFlagUsage)
	return cmd
}

func experimentResultsPlatform(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", true
	}
	switch strings.ToLower(value) {
	case "ios", "app_store":
		return "iOS", true
	case "android", "play_store":
		return "Android", true
	case "macos", "mac_app_store":
		return "macOS", true
	case "tvos":
		return "tvOS", true
	case "watchos":
		return "watchOS", true
	case "visionos":
		return "visionOS", true
	case "amazon":
		return "Amazon", true
	case "roku":
		return "Roku", true
	case "web":
		return "Web", true
	default:
		return value, false
	}
}

func experimentExposureStatus(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "exposed":
		return "exposed", nil
	case "not_exposed":
		return "not_exposed", nil
	default:
		return "", fmt.Errorf("exposure status must be exposed or not_exposed")
	}
}

func renderExperimentResults(rt *Runtime, experimentID string, results *api.ExperimentResults) error {
	if results.Iteration != nil {
		rt.Out.Field("Iteration", experimentIterationNumberLabel(results.Iteration.IterationNumber, results.Iteration.IsCurrent)+" · "+results.Iteration.ID+" · "+experimentIterationDates(results.Iteration))
	}
	rt.Out.Field("Currency", string(results.Currency))
	control := experimentResultVariantKey(results.ControlVariant)
	if control == "" {
		// Legacy responses omit control_variant and always use A as control.
		control = "a"
	}
	shownSections := 0
	for _, section := range results.Sections {
		valuesByMetric := make(map[int]map[string]api.ExperimentResultsValue)
		present := make(map[string]bool)
		for _, value := range section.Values {
			if value.Metric < 0 || value.Metric >= len(section.Metrics) || value.Segment < 0 || value.Segment >= len(section.Segments) || !section.Segments[value.Segment].IsTotal {
				continue
			}
			if valuesByMetric[value.Metric] == nil {
				valuesByMetric[value.Metric] = make(map[string]api.ExperimentResultsValue)
			}
			key := experimentResultVariantKey(value.Variant)
			valuesByMetric[value.Metric][key] = value
			present[key] = true
		}
		if len(valuesByMetric) == 0 {
			continue
		}
		columns := []string{"METRIC", "CONTROL (" + control + ")"}
		treatments := make([]string, 0, len(present))
		for key := range present {
			if key != control {
				treatments = append(treatments, key)
			}
		}
		// The API does not provide iteration order. Sort only for stable display.
		sort.Strings(treatments)
		for _, key := range treatments {
			columns = append(columns, "VARIANT "+key, "CHANGE "+key)
		}
		columns = append(columns, "UNIT")
		rows := make([][]string, 0, len(valuesByMetric))
		for i, metric := range section.Metrics {
			values := valuesByMetric[i]
			if len(values) == 0 {
				continue
			}
			row := []string{metric.Name, resultValue(values[control])}
			for _, key := range treatments {
				row = append(row, resultValue(values[key]), resultChange(values[key]))
			}
			row = append(row, metric.Unit)
			rows = append(rows, row)
		}
		shownSections++
		rt.Out.Title(section.Section)
		if err := rt.Out.RenderTable(output.Table{Columns: columns, Rows: rows}); err != nil {
			return err
		}
	}
	if shownSections == 0 {
		rt.Out.Info("No total-segment metrics available.")
		rt.Out.Hint("Use --json to inspect all segments and statistics.")
	}
	statistics := [][]string{}
	for _, metric := range results.Statistics {
		for _, raw := range metric.Variants {
			var variant api.ExperimentResultsVariantStatistic
			if err := json.Unmarshal(raw, &variant); err != nil {
				return err
			}
			if experimentResultVariantKey(variant.Name) == control {
				continue
			}
			statistics = append(statistics, []string{
				metric.MetricName,
				experimentResultVariantLabel(variant.Name, control),
				chanceToWinLabel(variant),
				liftIntervalLabel(variant),
			})
		}
	}
	if len(statistics) > 0 {
		rt.Out.Title("Decision signals")
		if err := rt.Out.RenderTable(output.Table{Columns: []string{"METRIC", "VARIANT", "CHANCE TO WIN", "95% LIFT INTERVAL"}, Rows: statistics}); err != nil {
			return err
		}
	}
	if results.PredictedLtv != nil {
		winner := experimentResultVariantLabel(string(results.PredictedLtv.PredictedWinnerVariant), control)
		rt.Out.Field("Predicted winner", winner)
		rt.Out.Field("Confidence", fmt.Sprintf("%d%%", results.PredictedLtv.Confidence))
	}
	if iteration := results.Iteration; iteration != nil {
		switch {
		case !iteration.IsCurrent:
			rt.Out.Hint(fmt.Sprintf("Results are from iteration %d. Remove --iteration to see the current iteration.", iteration.IterationNumber))
		case iteration.IterationNumber > 1:
			rt.Out.Hint("Each iteration has its own results. " + iterationsCommand(experimentID) + " lists them.")
		}
	}
	return nil
}

// Older results use labels; new results use keys. Keep this compatibility
// mapping in the renderer so JSON output preserves the API representation.
func experimentResultVariantKey(variant string) string {
	switch variant {
	case "Control":
		return "a"
	case "Treatment":
		return "b"
	case "TreatmentC":
		return "c"
	case "TreatmentD":
		return "d"
	default:
		return variant
	}
}

func experimentResultVariantLabel(variant, control string) string {
	key := experimentResultVariantKey(variant)
	return experimentVariantLabel(key, key == control)
}

func chanceToWinLabel(stat api.ExperimentResultsVariantStatistic) string {
	if stat.ChanceToWin != nil {
		return fmt.Sprintf("%.1f%%", *stat.ChanceToWin*100)
	}
	if stat.ChanceToWinStatus == "insufficient_data" {
		return "Need more data"
	}
	return "—"
}

func liftIntervalLabel(stat api.ExperimentResultsVariantStatistic) string {
	if stat.LiftCredibleIntervalLower != nil && stat.LiftCredibleIntervalUpper != nil {
		return fmt.Sprintf("%+.1f%% to %+.1f%%", *stat.LiftCredibleIntervalLower, *stat.LiftCredibleIntervalUpper)
	}
	if stat.LiftCredibleIntervalStatus == "insufficient_data" {
		return "Need more data"
	}
	return "—"
}

func resultValue(value api.ExperimentResultsValue) string {
	if value.Value == nil {
		return "—"
	}
	return strconv.FormatFloat(*value.Value, 'f', -1, 64)
}

func resultChange(value api.ExperimentResultsValue) string {
	if value.Change == nil {
		return "—"
	}
	return fmt.Sprintf("%+.2f%%", *value.Change)
}
