package cli

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
	"github.com/revenuecat/cli/internal/tui"
)

func newExperimentsCreateCmd() *cobra.Command {
	var name, control, treatment, primaryMetric, config string
	var enrollment int
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a draft experiment",
		Long:  "Creates a draft comparing two Offerings. Use --config for audience_id (an audience ID, or omit/null to target all eligible customers), placements, offering_c_id/offering_d_id, secondary_metrics, enrollment_mode, and experiment_duration_settings. Run rc schema experiments create for config fields and accepted values. Creating a draft does not enroll customers.",
		Example: `  rc experiments create --name "New paywall" --control ofrng_a --treatment ofrng_b --enrollment 50 --primary-metric initial_conversion_rate
  echo '{"display_name":"New paywall","offering_a_id":"ofrng_a","offering_b_id":"ofrng_b","enrollment_percentage":50,"audience_id":"aud_123","primary_metric":"initial_conversion_rate"}' | rc experiments create --config - --json --no-input`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			body := api.ExperimentCreate{}
			if config != "" {
				var input struct {
					api.ExperimentCreate
					TargetingConditions json.RawMessage `json:"targeting_conditions"`
				}
				if err := readJSONConfig(config, &input); err != nil {
					return err
				}
				if input.TargetingConditions != nil {
					return errTargetingConditionsUnsupported
				}
				body = input.ExperimentCreate
			}
			if cmd.Flags().Changed("name") {
				body.DisplayName = name
			}
			if cmd.Flags().Changed("control") {
				body.OfferingAID = control
			}
			if cmd.Flags().Changed("treatment") {
				body.OfferingBID = treatment
			}
			if cmd.Flags().Changed("enrollment") {
				body.EnrollmentPercentage = enrollment
			}
			if cmd.Flags().Changed("primary-metric") {
				body.PrimaryMetric = primaryMetric
			}
			if !rt.CanPrompt() {
				var missing []string
				if body.DisplayName == "" {
					missing = append(missing, "--name")
				}
				if body.OfferingAID == "" {
					missing = append(missing, "--control")
				}
				if body.OfferingBID == "" {
					missing = append(missing, "--treatment")
				}
				if body.EnrollmentPercentage == 0 {
					missing = append(missing, "--enrollment")
				}
				if body.PrimaryMetric == "" {
					missing = append(missing, "--primary-metric")
				}
				if len(missing) > 0 {
					return fmt.Errorf("experiment input required: pass %s or --config <file>", strings.Join(missing, ", "))
				}
			} else {
				form := tui.Form(false)
				if body.DisplayName == "" {
					form.Field(huh.NewInput().Title("Experiment name").Value(&body.DisplayName).Validate(tui.Required("name")))
				}
				if body.EnrollmentPercentage == 0 {
					percent := "50"
					form.Field(huh.NewInput().Title("Enrollment percentage (1–100)").Value(&percent))
					if err := form.Run(); err != nil {
						return err
					}
					body.EnrollmentPercentage, err = strconv.Atoi(percent)
					if err != nil {
						return fmt.Errorf("enrollment must be an integer from 1 to 100")
					}
				} else if err := form.Run(); err != nil {
					return err
				}
				if body.PrimaryMetric == "" {
					if body.PrimaryMetric, err = pickPrimaryMetric(rt); err != nil {
						return err
					}
				}
				if body.OfferingAID == "" || body.OfferingBID == "" {
					client, err := rt.API()
					if err != nil {
						return err
					}
					fetch := func() ([]PickerItem, error) {
						return offeringPickerItems(cmd.Context(), client, projectID)
					}
					if body.OfferingAID == "" {
						body.OfferingAID, err = requireID(rt, "", "control offering", fetch)
						if err != nil {
							return err
						}
					}
					if body.OfferingBID == "" {
						body.OfferingBID, err = requireID(rt, "", "treatment offering", fetch)
						if err != nil {
							return err
						}
					}
				}
			}
			if body.OfferingAID == body.OfferingBID {
				return fmt.Errorf("control and treatment must use different Offerings")
			}
			if body.EnrollmentPercentage < 1 || body.EnrollmentPercentage > 100 {
				return fmt.Errorf("enrollment must be an integer from 1 to 100")
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			if err := validExperimentPlacements(body.Placements); err != nil {
				return err
			}
			experiment, err := client.Experiments.Create(cmd.Context(), projectID, body)
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Created draft experiment %s", experiment.ID))
			rt.Out.Hint("rc experiments start " + experiment.ID)
			return renderExperimentShow(rt, experiment)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "experiment display name")
	cmd.Flags().StringVar(&control, "control", "", "control Offering ID")
	cmd.Flags().StringVar(&treatment, "treatment", "", "treatment Offering ID")
	cmd.Flags().IntVar(&enrollment, "enrollment", 0, "percentage of eligible customers to enroll (1–100)")
	addPrimaryMetricFlag(cmd, &primaryMetric, "primary metric, such as initial_conversion_rate; rc schema experiments create lists all values")
	cmd.Flags().StringVar(&config, "config", "", "JSON config file; use - for stdin")
	CreateExperimentFlags{
		DisplayName:                Handwritten("name", "config"),
		EnrollmentPercentage:       Handwritten("enrollment", "config"),
		OfferingAId:                Handwritten("control", "config"),
		OfferingBId:                Handwritten("treatment", "config"),
		OfferingCId:                Handwritten("config"),
		OfferingDId:                Handwritten("config"),
		TargetingConditions:        Ignore(),
		AudienceID:                 Handwritten("config"),
		Placements:                 Handwritten("config"),
		Notes:                      Handwritten("config"),
		ExperimentType:             Handwritten("config"),
		PrimaryMetric:              Handwritten("primary-metric", "config"),
		SecondaryMetrics:           Handwritten("config"),
		EnrollmentMode:             Handwritten("config"),
		ExperimentDurationSettings: Handwritten("config"),
	}.Register(cmd)
	return cmd
}

func newExperimentsUpdateCmd() *cobra.Command {
	var config string
	cmd := &cobra.Command{
		Use:         "update [id]",
		Annotations: requiresConfirmationWhen("Only when the experiment is running."),
		Short:       "Update an experiment",
		Long:        "Partially updates an experiment from a JSON object. Only supplied fields change. Running experiments accept only enrollment_percentage, which applies to the current iteration, and require confirmation. Paused experiments cannot be edited. Run rc schema experiments update to inspect config fields.",
		Example:     `  echo '{"display_name":"Updated test"}' | rc experiments update exp123 --config - --no-input`,
		Args:        cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if config == "" {
				return fmt.Errorf("pass --config <file> or --config - for stdin")
			}
			body := api.ExperimentUpdate{}
			if err := readJSONConfig(config, &body); err != nil {
				return err
			}
			if len(body) == 0 {
				return fmt.Errorf("config must contain at least one field")
			}
			if err := validExperimentUpdate(body); err != nil {
				return err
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
			current, err := client.Experiments.Get(cmd.Context(), projectID, id, api.ExperimentGetOptions{})
			if err != nil {
				return err
			}
			if current.Status != "draft" && current.Status != "running" {
				return fmt.Errorf("experiment %s is %s; only drafts and running experiments can be updated", id, current.Status)
			}
			if current.Status == "running" {
				for field := range body {
					if field != "enrollment_percentage" {
						return fmt.Errorf("running experiments accept only enrollment_percentage; remove %q", field)
					}
				}
				showExperimentEnrollmentState(rt, current, "Review the current experiment before changing enrollment.")
				showExperimentUpdateChanges(rt, body)
				rt.Out.Notice("Changes to a running experiment may affect customers being enrolled now.")
				rt.Out.Plan([]string{"Update the running experiment"})
				if err := confirmOrAbort(rt, "Update running experiment now?"); err != nil {
					return err
				}
			}
			experiment, err := client.Experiments.Update(cmd.Context(), projectID, id, body)
			if err != nil {
				return err
			}
			rt.Out.Success("Updated experiment " + experiment.ID)
			return renderExperimentShow(rt, experiment)
		},
	}
	cmd.Flags().StringVar(&config, "config", "", "JSON object of fields to update; use - for stdin")
	UpdateExperimentFlags{
		DisplayName:                Handwritten("config"),
		EnrollmentPercentage:       Handwritten("config"),
		OfferingAId:                Handwritten("config"),
		OfferingBId:                Handwritten("config"),
		OfferingCId:                Handwritten("config"),
		OfferingDId:                Handwritten("config"),
		TargetingConditions:        Handwritten("config"),
		AudienceID:                 Handwritten("config"),
		Placements:                 Handwritten("config"),
		Notes:                      Handwritten("config"),
		ExperimentType:             Handwritten("config"),
		PrimaryMetric:              Handwritten("config"),
		SecondaryMetrics:           Handwritten("config"),
		EnrollmentMode:             Handwritten("config"),
		ExperimentDurationSettings: Handwritten("config"),
	}.Register(cmd)
	return cmd
}

func newExperimentsStartCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "start [id]",
		Annotations: withOperations(requiresConfirmation(), "start-experiment"),
		Short:       "Start a draft experiment",
		Long:        "Starts enrollment for the experiment after showing its current configuration. Requires confirmation or --yes.",
		Args:        cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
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
			current, err := client.Experiments.Get(cmd.Context(), projectID, id, api.ExperimentGetOptions{})
			if err != nil {
				return err
			}
			if current.Status != "draft" {
				return fmt.Errorf("experiment %s is %s; only drafts can be started", id, current.Status)
			}
			showExperimentEnrollmentState(rt, current, "Start enrolling eligible customers in the experiment.")
			rt.Out.Plan([]string{"Start the experiment and enroll eligible customers"})
			if err := confirmOrAbort(rt, "Start experiment now?"); err != nil {
				return err
			}
			rt.Out.Info("Starting experiment…")
			experiment, err := client.Experiments.Start(cmd.Context(), projectID, id)
			if err != nil {
				return err
			}
			rt.Out.Success("Started experiment " + experiment.ID)
			if err := rt.Out.RenderCard(output.Card{
				Title:    experiment.DisplayName,
				Sections: []output.CardSection{{Lines: []output.CardLine{{Key: "ID", Value: experiment.ID}, {Key: "Status", Value: experiment.Status}}}},
				Raw:      experiment,
			}); err != nil {
				return err
			}
			rt.Out.Hint("rc experiments results " + experiment.ID)
			return nil
		},
	}
}

func showExperimentEnrollmentState(rt *Runtime, current *api.Experiment, lead string) {
	rt.Out.Title("Experiment — " + current.DisplayName)
	rt.Out.Lead(lead)
	rt.Out.Field("Status", current.Status)
	if current.Iteration != nil {
		rt.Out.Field("Iteration", experimentIterationNumberLabel(current.Iteration))
	}
	for _, variant := range current.Variants {
		rt.Out.Field(experimentVariantLabel(variant.Key, variant.IsControl), experimentOfferingLabel(variant.Offering))
	}
	if current.EnrollmentPercent != nil {
		rt.Out.Field("Enrollment", fmt.Sprintf("%d%%", *current.EnrollmentPercent))
	}
	for _, line := range experimentAudienceLines(current) {
		rt.Out.Field(line.Key, line.Value)
	}
	for _, placement := range experimentPlacementLines(current.Variants) {
		rt.Out.Field("Placement: "+placement.Key, placement.Value)
	}
	if current.ExperimentType != nil {
		rt.Out.Field("Type", *current.ExperimentType)
	}
	if current.PrimaryMetric != nil {
		rt.Out.Field("Primary metric", *current.PrimaryMetric)
	}
	if len(current.SecondaryMetrics) > 0 {
		rt.Out.Field("Secondary metrics", strings.Join(current.SecondaryMetrics, ", "))
	}
	if current.EnrollmentMode != nil {
		rt.Out.Field("Enrollment mode", *current.EnrollmentMode)
	}
	if current.DurationSettings != nil {
		rt.Out.Field("Duration", experimentDurationSummary(current.DurationSettings))
	}
	if current.Priority != nil {
		rt.Out.Field("Priority", strconv.Itoa(*current.Priority))
	}
	if len(current.Conflicts) > 0 {
		rt.Out.Notice("Experiment conflicts: " + experimentConflictsSummary(current.Conflicts))
	}
}

func newExperimentsPauseCmd() *cobra.Command {
	return &cobra.Command{
		Use: "pause [id]", Short: "Pause an experiment", Long: "Pauses enrollment after showing the current experiment configuration. Requires confirmation or --yes.", Args: cobra.MaximumNArgs(1),
		Annotations: withOperations(requiresConfirmation(), "pause-experiment"),
		RunE: func(cmd *cobra.Command, args []string) error {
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
			current, err := client.Experiments.Get(cmd.Context(), projectID, id, api.ExperimentGetOptions{})
			if err != nil {
				return err
			}
			if current.Status != "running" {
				return fmt.Errorf("experiment %s is %s; only running experiments can be paused", id, current.Status)
			}
			showExperimentEnrollmentState(rt, current, "Pause enrollment in the experiment.")
			rt.Out.Plan([]string{"Pause the experiment and stop enrolling customers"})
			if err := confirmOrAbort(rt, "Pause experiment now?"); err != nil {
				return err
			}
			rt.Out.Info("Pausing experiment…")
			experiment, err := client.Experiments.Pause(cmd.Context(), projectID, id)
			if err != nil {
				return err
			}
			rt.Out.Success("Paused experiment " + experiment.ID)
			return renderExperimentShow(rt, experiment)
		},
	}
}

func newExperimentsResumeCmd() *cobra.Command {
	return &cobra.Command{
		Use: "resume [id]", Short: "Resume enrollment in a paused experiment", Args: cobra.MaximumNArgs(1),
		Annotations: withOperations(requiresConfirmation(), "resume-experiment"),
		RunE: func(cmd *cobra.Command, args []string) error {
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
			current, err := client.Experiments.Get(cmd.Context(), projectID, id, api.ExperimentGetOptions{})
			if err != nil {
				return err
			}
			if current.Status != "paused" {
				return fmt.Errorf("experiment %s is %s; only paused experiments can be resumed", id, current.Status)
			}
			showExperimentEnrollmentState(rt, current, "Resume enrolling eligible customers in the experiment.")
			rt.Out.Plan([]string{"Resume the experiment and enroll eligible customers"})
			if err := confirmOrAbort(rt, "Resume experiment now?"); err != nil {
				return err
			}
			rt.Out.Info("Resuming experiment…")
			experiment, err := client.Experiments.Resume(cmd.Context(), projectID, id)
			if err != nil {
				return err
			}
			rt.Out.Success("Resumed experiment " + experiment.ID)
			return renderExperimentShow(rt, experiment)
		},
	}
}

func newExperimentsStopCmd() *cobra.Command {
	return &cobra.Command{
		Use: "stop [id]", Short: "Permanently stop an experiment", Args: cobra.MaximumNArgs(1),
		Annotations: withOperations(requiresConfirmation(), "stop-experiment"),
		RunE: func(cmd *cobra.Command, args []string) error {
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
			current, err := client.Experiments.Get(cmd.Context(), projectID, id, api.ExperimentGetOptions{})
			if err != nil {
				return err
			}
			showExperimentEnrollmentState(rt, current, "Permanently stop the experiment.")
			rt.Out.Plan([]string{"Stop the experiment permanently"})
			if err := confirmOrAbort(rt, "Permanently stop experiment "+output.SanitizeLine(current.DisplayName)+" ("+output.SanitizeLine(id)+")?"); err != nil {
				return err
			}
			experiment, err := client.Experiments.Stop(cmd.Context(), projectID, id)
			if err != nil {
				return err
			}
			rt.Out.Success("Stopped experiment " + experiment.ID)
			return renderExperimentShow(rt, experiment)
		},
	}
}

func newExperimentsDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "delete [id]",
		Annotations: withOperations(requiresConfirmation(), "delete-experiment"),
		Short:       "Delete a draft experiment",
		Long:        "Permanently deletes a draft experiment. Requires confirmation or --yes.",
		Args:        cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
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
			current, err := client.Experiments.Get(cmd.Context(), projectID, id, api.ExperimentGetOptions{})
			if err != nil {
				return err
			}
			if current.Status != "draft" {
				return fmt.Errorf("experiment %s is %s; only draft experiments can be deleted", id, current.Status)
			}
			if err := confirmOrAbort(rt, "Delete draft experiment "+output.SanitizeLine(current.DisplayName)+" ("+output.SanitizeLine(id)+")?"); err != nil {
				return err
			}
			if err := client.Experiments.Delete(cmd.Context(), projectID, id); err != nil {
				return err
			}
			rt.Out.Success("Deleted experiment " + id)
			return rt.Out.Render(map[string]any{"id": id, "deleted": true})
		},
	}
}

func validExperimentUpdate(body api.ExperimentUpdate) error {
	allowed := map[string]bool{
		"display_name": true, "enrollment_percentage": true, "offering_a_id": true,
		"offering_b_id": true, "offering_c_id": true, "offering_d_id": true,
		"audience_id": true, "placements": true,
		"notes": true, "experiment_type": true, "primary_metric": true,
		"secondary_metrics": true, "enrollment_mode": true, "experiment_duration_settings": true,
	}
	if _, ok := body["targeting_conditions"]; ok {
		return errTargetingConditionsUnsupported
	}
	for key, value := range body {
		if !allowed[key] {
			return fmt.Errorf("unknown experiment field %q", key)
		}
		if !json.Valid(value) {
			return fmt.Errorf("invalid JSON value for %q", key)
		}
		if key == "placements" {
			if err := validExperimentPlacements(value); err != nil {
				return err
			}
		}
		if key == "enrollment_percentage" {
			var percentage int
			if err := json.Unmarshal(value, &percentage); err != nil || percentage < 1 || percentage > 100 {
				return fmt.Errorf("enrollment must be an integer from 1 to 100")
			}
		}
	}
	return nil
}

func validExperimentPlacements(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	var placements struct {
		FallbackA *string           `json:"fallback_offering_a_id"`
		FallbackB *string           `json:"fallback_offering_b_id"`
		FallbackC *string           `json:"fallback_offering_c_id"`
		FallbackD *string           `json:"fallback_offering_d_id"`
		Offerings []json.RawMessage `json:"placement_offerings"`
	}
	if err := json.Unmarshal(raw, &placements); err != nil {
		return fmt.Errorf("placements must be an object or null")
	}
	if len(placements.Offerings) == 0 && (placements.FallbackA != nil || placements.FallbackB != nil || placements.FallbackC != nil || placements.FallbackD != nil) {
		return fmt.Errorf("placements with fallback Offering IDs require at least one placement_offerings entry; the API otherwise discards the fallbacks")
	}
	return nil
}

func addPrimaryMetricFlag(cmd *cobra.Command, value *string, usage string) {
	cmd.Flags().StringVar(value, "primary-metric", "", usage)
	_ = cmd.RegisterFlagCompletionFunc("primary-metric", cobra.FixedCompletions(experimentPrimaryMetrics, cobra.ShellCompDirectiveNoFileComp))
}

func pickPrimaryMetric(rt *Runtime) (string, error) {
	choices := make([]Choice[string], len(experimentPrimaryMetrics))
	for i, metric := range experimentPrimaryMetrics {
		choices[i] = Choice[string]{Value: metric, Label: metric, Flag: "--primary-metric " + metric}
	}
	return decide(rt, "Metric", nil, choices)
}
