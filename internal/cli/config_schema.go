package cli

import "github.com/spf13/cobra"

func configFieldsFor(cmd *cobra.Command) map[string]any {
	switch commandPath(cmd) {
	case "rc experiments create":
		return experimentConfigFields(true)
	case "rc experiments update":
		return experimentConfigFields(false)
	case "rc targeting create":
		return targetingConfigFields(true)
	case "rc targeting update":
		return targetingConfigFields(false)
	case "rc flows create":
		return flowConfigFields(true)
	case "rc flows update":
		return flowConfigFields(false)
	case "rc integrations create", "rc integrations update":
		required := []string{"vendor"}
		if cmd.Name() == "create" {
			required = append(required, "settings")
		}
		return map[string]any{"type": "object", "required": required, "additionalProperties": false, "properties": map[string]any{
			"vendor":   configField("string", "Vendor ID from rc integrations vendors list. Cannot change on update."),
			"settings": configField("object", "Use rc integrations vendors show <vendor> for the project schema. Supply secrets through stdin."),
			"name":     configField("string", "Name for vendors that allow multiple integrations."),
			"app_ids":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "App IDs for per-app integrations. An empty list selects every app."},
			"status":   configEnum("Active by default on create.", "active", "disabled"),
		}}
	case "rc customer-center update":
		return customerCenterConfigFields()
	case "rc ui-config update":
		return uiConfigFields()
	}
	return nil
}

func customerCenterConfigFields() map[string]any {
	section := func(description string, required ...string) map[string]any {
		field := map[string]any{"type": "object", "description": description + " Replaces the stored section and fields left out take their default values, so start from the one rc customer-center show returns."}
		if len(required) > 0 {
			field["required"] = required
		}
		return field
	}
	return map[string]any{"type": "object", "additionalProperties": false, "description": "Send only the sections to change; sections left out are unchanged. Fields this version of rc doesn't know are rejected, not dropped; update rc if a field is new in the API. A required field left out of a section is an error, so keep every field rc customer-center show returns.", "properties": map[string]any{
		"screens":            section("MANAGEMENT and NO_ACTIVE screens with their paths.", "MANAGEMENT", "NO_ACTIVE"),
		"appearance":         section("Light and dark colors.", "light", "dark"),
		"promotional_offers": section("Promotional offers keyed by offer key."),
		"support":            section("Support email and support ticket settings.", "email"),
		"change_plans":       map[string]any{"type": "array", "description": "App Store subscription groups for changing plans. Replaces the stored list."},
		"localization":       map[string]any{"type": "object", "required": []string{"localized_strings"}, "description": "Only localized_strings; the default and supported locales can't be changed, so drop them from what rc customer-center show returns. localized_strings merges by key and locale: null removes a string or a translation, and {} changes no strings."},
	}}
}

func uiConfigFields() map[string]any {
	const replaces = " Replaces the whole stored section: entries left out are removed, so start from the one rc ui-config show returns."
	keyed := func(description string, entry map[string]any) map[string]any {
		return map[string]any{"type": "object", "description": description + replaces, "additionalProperties": entry}
	}
	platformFont := func(platform string) map[string]any {
		return map[string]any{"type": "object", "required": []string{"type"}, "description": platform + " font.", "properties": map[string]any{
			"type":   configEnum("How the font is referenced.", "name", "google_fonts", "url"),
			"value":  map[string]any{"type": []string{"string", "null"}, "description": "Font family name, Google Fonts name, or URL, depending on type."},
			"family": configField("string", "Family name of an uploaded font."),
			"style":  configField("string", "Style of an uploaded font."),
			"weight": configField("integer", "Weight of an uploaded font."),
			"url":    configField("string", "URL of an uploaded font file."),
			"hash":   map[string]any{"type": []string{"string", "null"}, "description": "Hash of an uploaded font file."},
		}}
	}
	return map[string]any{"type": "object", "additionalProperties": false, "description": "Send only the sections to change; sections left out are unchanged.", "properties": map[string]any{
		"fonts": keyed("Fonts keyed by name.", map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
			"ios": platformFont("iOS"), "android": platformFont("Android"), "web": platformFont("Web"),
		}}),
		"presets": map[string]any{"type": "object", "required": []string{"saved_colors", "saved_gradients"}, "description": "Saved colors and gradients offered in the paywall editor." + replaces, "properties": map[string]any{
			"saved_colors": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Hex colors."},
			"saved_gradients": map[string]any{"type": "array", "items": map[string]any{"type": "object", "required": []string{"type", "points"}, "properties": map[string]any{
				"type":    configEnum("Gradient type.", "linear", "radial"),
				"name":    map[string]any{"type": []string{"string", "null"}, "description": "Gradient name."},
				"degrees": map[string]any{"type": []string{"number", "null"}, "description": "Angle of a linear gradient."},
				"points": map[string]any{"type": "array", "items": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"color", "percent"}, "properties": map[string]any{
					"color":   configField("string", "Hex color at this stop."),
					"percent": configField("number", "Position from 0 to 100."),
				}}},
			}}},
		}},
		"custom_variables": keyed("Custom variables keyed by name. Use only letters, numbers and underscores in names.", map[string]any{"type": "object", "required": []string{"type", "default_value"}, "properties": map[string]any{
			"type":          configEnum("Variable type.", "string", "boolean", "number"),
			"default_value": configField("string", `Always a string: "true" or "false" for a boolean, a valid number for a number.`),
		}}),
	}}
}

func flowConfigFields(create bool) map[string]any {
	nullable := func(kind, description string) map[string]any {
		return map[string]any{"type": []string{kind, "null"}, "description": description + " Null clears it."}
	}
	steps := "Object keyed by step ID; each value has type, screen content under screen, triggers, and outputs. rc flows export writes valid steps."
	fields := map[string]any{
		"display_name":            configField("string", "Flow name"),
		"initial_step_id":         nullable("string", "Step ID the Flow starts at."),
		"single_step_fallback_id": nullable("string", "Step ID used as the single-step fallback. A paywall Flow needs one to publish."),
		"app_id":                  nullable("string", "ID of the app in the project the Flow is served under."),
		"content_max_width":       map[string]any{"description": "Maximum content width. Null clears it."},
		"metadata":                map[string]any{"type": []string{"object", "null"}, "description": "Only cookie_consent, dark_mode_enabled and safe_area_fallback_color; merged key by key, and a null value deletes that key."},
		"custom_parameters":       map[string]any{"description": "Custom URL parameters keyed by ID, each {name, type}; replaces the whole map. Null clears it."},
	}
	if create {
		fields["type"] = configEnum("Flow type", flowCreateTypes...)
		fields["steps"] = map[string]any{"type": "object", "description": steps}
		return map[string]any{"type": "object", "properties": fields, "required": []string{"display_name", "type"}, "description": "Creates an unpublished draft."}
	}
	fields["revision"] = map[string]any{"type": "integer", "description": "Current revision from flows export or flows show; a stale revision fails without saving."}
	fields["updated_steps"] = map[string]any{"type": "object", "description": "Step patches keyed by step ID; omitted steps are preserved. " + steps}
	fields["deleted_step_ids"] = map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "IDs of steps to remove."}
	return map[string]any{"type": "object", "properties": fields, "required": []string{"revision"}, "description": "Partial update of a draft; rc flows export produces a valid file. Does not publish."}
}

func targetingConfigFields(create bool) map[string]any {
	schedule := map[string]any{"type": "object", "description": "UTC timestamps ending in Z. Legacy Offering rules require start_date; set state to active with a future start_date to serve later.", "required_for_legacy": []string{"start_date"}, "properties": map[string]any{
		"start_date": map[string]any{"type": []string{"string", "null"}, "description": "Start time in UTC, for example 2026-05-25T10:00:00Z. Null means no start date for a checkpoint rule; Offering schedules require a start date."},
		"end_date":   map[string]any{"type": []string{"string", "null"}, "description": "End time in UTC; omit or set null for no end date."},
	}}
	placements := map[string]any{"type": []string{"object", "null"}, "description": "Legacy rules only. On update, omit to keep overrides or set null to remove them; both fields are required when providing an object.", "required": []string{"fallback_offering_id", "placement_offerings"}, "properties": map[string]any{
		"fallback_offering_id": map[string]any{"type": []string{"string", "null"}, "description": "Fallback Offering ID; null means no fallback."},
		"placement_offerings": map[string]any{"type": "array", "items": map[string]any{
			"type": "object", "required": []string{"placement_identifier", "offering_id"}, "properties": map[string]any{
				"placement_identifier": configField("string", "Placement identifier, such as onboarding"),
				"offering_id":          map[string]any{"type": []string{"string", "null"}, "description": "Offering ID for this placement; null means no Offering override."},
			},
		}},
	}}
	fields := map[string]any{
		"position":       map[string]any{"type": "integer", "minimum": 1, "description": "One-based priority among rules in the same state; legacy rules only. List preserves evaluation order, but the API does not return absolute positions."},
		"state":          configEnum("Legacy Offering rules use active or inactive; use active with a future schedule.start_date to serve later. The scheduled state is checkpoint-only.", "active", "inactive", "scheduled"),
		"display_name":   configField("string", "Rule name"),
		"offering_id":    configField("string", "Offering ID served by a legacy rule"),
		"audience_id":    map[string]any{"type": []string{"string", "null"}, "description": "Saved audience ID; mutually exclusive with audience_rules and conditions. When switching a rule from conditions to an audience, set conditions to []. To change a rule that has an audience to custom filters, use audience_rules. A checkpoint rule needs audience_id or audience_rules, and cannot set audience_id to null."},
		"audience_rules": targetingAudienceRulesSchema(create),
		"conditions":     targetingConditionsSchema(),
		"schedule":       schedule,
		"placements":     placements,
	}
	if create {
		schedule["type"] = []string{"object", "null"}
		fields["rule_type"] = configEnum("Rule type; defaults to legacy", "legacy", "checkpoint")
		fields["id"] = configField("string", "Optional custom ID for a legacy rule")
		fields["flow_id"] = configField("string", "Flow ID served by a checkpoint rule")
		fields["frequency_cap"] = targetingFrequencyCapSchema(false)
		fields["checkpoints"] = map[string]any{"type": "array", "minItems": 1, "maxItems": 50, "description": "1 to 50 checkpoints for a checkpoint rule, each listed once", "items": map[string]any{
			"type": "object", "required": []string{"checkpoint_id"}, "properties": map[string]any{
				"checkpoint_id": configField("string", "Checkpoint ID"),
				"position":      map[string]any{"type": "integer", "minimum": 0, "description": "Priority within the checkpoint"},
			},
		}}
		return map[string]any{
			"type": "object", "properties": fields,
			"description": "Legacy: display_name and offering_id required. Checkpoint: rule_type, display_name, flow_id, checkpoints, and either audience_id or audience_rules required.",
			"if":          map[string]any{"required": []string{"frequency_cap"}},
			"then": map[string]any{
				"required": []string{"rule_type"},
				"properties": map[string]any{
					"rule_type": map[string]any{"const": "checkpoint"},
					"state":     map[string]any{"default": "inactive"},
				},
				"if": map[string]any{
					"required":   []string{"state"},
					"properties": map[string]any{"state": map[string]any{"const": "scheduled"}},
				},
				"then": map[string]any{
					"required": []string{"schedule"},
					"properties": map[string]any{
						"schedule": map[string]any{
							"type":     "object",
							"required": []string{"start_date"},
							"properties": map[string]any{
								"start_date": map[string]any{"type": "string", "minLength": 1},
							},
						},
					},
				},
			},
		}
	}
	schedule["type"] = []string{"object", "null"}
	schedule["description"] = "Omit to keep the current schedule. Set null to remove it, or provide UTC timestamps. Offering rules require start_date and state active to serve later; checkpoint rules allow an omitted start_date unless state is scheduled."
	fields["frequency_cap"] = targetingFrequencyCapSchema(true)
	fields["flow_id"] = configField("string", "Flow ID served by a checkpoint rule; checkpoint-only")
	fields["checkpoints"] = map[string]any{
		"type": "array", "minItems": 1, "maxItems": 50,
		"description": "Replaces the checkpoints of a checkpoint rule, 1 to 50, each listed once. A checkpoint the rule already has keeps its position; a new one adds the rule after its existing rules. Position cannot be set here.",
		"items": map[string]any{
			"type": "object", "required": []string{"checkpoint_id"}, "additionalProperties": false,
			"properties": map[string]any{"checkpoint_id": configField("string", "Checkpoint ID")},
		},
	}
	fields["discard_draft"] = configField("boolean", "Checkpoint rules only. Set to true to discard the whole Dashboard draft if it conflicts with this update; otherwise the API refuses the update. Requires confirmation.")
	return map[string]any{
		"type": "object", "properties": fields,
		"description": "Partial update. Active or scheduled rules, and discard_draft, require confirmation. Checkpoint targeting rules accept state, display_name, audience_id (non-null), audience_rules, flow_id, checkpoints, schedule, frequency_cap, and discard_draft; Offering fields, conditions, and position are legacy-only.",
	}
}

func targetingAudienceRulesSchema(create bool) map[string]any {
	description := "Custom audience filters for this rule; mutually exclusive with audience_id and conditions. A customer matches when every condition in any group matches. An empty groups list means every customer. Checkpoint rules can also filter on custom variables, but not on every customer field."
	if !create {
		description += " Replaces the rule's current audience or conditions."
	}
	return map[string]any{
		"type": "object", "required": []string{"groups"}, "additionalProperties": false, "description": description,
		"properties": map[string]any{"groups": map[string]any{"type": "array", "items": map[string]any{
			"type": "object", "required": []string{"conditions"}, "additionalProperties": false,
			"properties": map[string]any{"conditions": map[string]any{"type": "array", "items": map[string]any{
				"type": "object", "required": []string{"field", "operator"}, "additionalProperties": false,
				"description": "Same conditions as rc audiences create. rc api model AudienceRuleCondition lists the fields and operators, and rc audiences filters <field> lists the known values.",
				"properties": map[string]any{
					"field":    configField("string", "Customer field, such as country, status, or customAttribute:<key>. On checkpoint rules also customVariable:<key>, customVariable:boolean:<key>, or customVariable:number:<key>."),
					"operator": configField("string", "Comparison operator, such as is, isNot, or isAnyOf"),
					"value":    configField("string", "Value to compare with; comma-separated for operators that take several values. Omit for isEmpty and isNotEmpty."),
					"currency": configField("string", "Currency for totalSpent and totalAdRevenue; defaults to USD"),
				},
			}}},
		}}},
		"examples": []map[string]any{{"groups": []map[string]any{{"conditions": []map[string]any{{"field": "country", "operator": "is", "value": "DE"}}}}}},
	}
}

func targetingFrequencyCapSchema(update bool) map[string]any {
	field := map[string]any{
		"type": "array", "minItems": 1, "maxItems": 1,
		"description": "Checkpoint rules only. Exactly one cap. State defaults to inactive. Active and scheduled creates require confirmation. Scheduled creates require schedule.start_date. The --state flag overrides the config value. Omit frequency_cap to create an uncapped rule.",
		"items": map[string]any{
			"type": "object", "required": []string{"max", "mode"}, "additionalProperties": false,
			"properties": map[string]any{
				"max":            map[string]any{"type": "integer", "minimum": 1, "description": "Maximum deliveries per customer in the window, session, or since install."},
				"mode":           configEnum("period is a rolling window, session is one app session, ever is since install.", "period", "session", "ever"),
				"window_seconds": map[string]any{"type": "integer", "minimum": 60, "multipleOf": 60, "description": "Rolling window length. Required for period; not allowed for session or ever.", "examples": []int{86400}},
			},
			"if":   map[string]any{"properties": map[string]any{"mode": map[string]any{"const": "period"}}},
			"then": map[string]any{"required": []string{"window_seconds"}},
			"else": map[string]any{"not": map[string]any{"required": []string{"window_seconds"}}},
		},
	}
	if update {
		field["type"] = []string{"array", "null"}
		field["description"] = "Checkpoint targeting rules only. Omit to keep the current cap, set null to clear it, or provide one cap to replace it. If a Dashboard draft conflicts, publish it or set discard_draft."
	}
	return field
}

func configField(kind, description string) map[string]any {
	return map[string]any{"type": kind, "description": description}
}

func configEnum(description string, values ...string) map[string]any {
	return map[string]any{"type": "string", "description": description, "enum": values}
}

var experimentPrimaryMetrics = []string{
	"initial_conversions", "initial_conversion_rate", "trials_started", "trials_completed",
	"trials_converted", "trial_conversion_rate", "paid_customers", "conversion_to_paying",
	"active_subscribers", "churned_subscribers", "refunded_customers", "realized_ltv_revenue",
	"realized_ltv_per_customer", "realized_ltv_per_paying_customer", "total_mrr",
	"mrr_per_customer", "mrr_per_paying_customer",
}

func experimentConfigFields(create bool) map[string]any {
	// offering_a_id is the control, as with --control.
	label := func(key string) string { return experimentVariantLabel(key, key == "a") }
	fallback := func(key string) map[string]any {
		return map[string]any{"type": []string{"string", "null"}, "description": label(key) + " fallback Offering ID, for placements not in placement_offerings. Null means no fallback Offering. Otherwise it must be the same Offering as offering_" + key + "_id."}
	}
	placementOffering := func(key string) map[string]any {
		return map[string]any{"type": []string{"string", "null"}, "description": label(key) + " Offering ID for this placement. Null or missing means that this variant shows no paywall on this placement."}
	}
	placements := map[string]any{
		"type": "object", "description": "Fallback Offerings and per-placement overrides",
		"properties": map[string]any{
			"fallback_offering_a_id": fallback("a"),
			"fallback_offering_b_id": fallback("b"),
			"fallback_offering_c_id": fallback("c"),
			"fallback_offering_d_id": fallback("d"),
			"placement_offerings": map[string]any{
				"type": "array", "items": map[string]any{"type": "object", "required": []string{"placement_identifier"}, "properties": map[string]any{
					"placement_identifier": configField("string", "Placement identifier, such as onboarding"),
					"offering_a_id":        placementOffering("a"),
					"offering_b_id":        placementOffering("b"),
					"offering_c_id":        placementOffering("c"),
					"offering_d_id":        placementOffering("d"),
				}},
			},
		},
	}
	var fallbackFields []map[string]any
	for _, field := range []string{"fallback_offering_a_id", "fallback_offering_b_id", "fallback_offering_c_id", "fallback_offering_d_id"} {
		fallbackFields = append(fallbackFields, map[string]any{"required": []string{field}, "properties": map[string]any{field: map[string]any{"type": "string"}}})
	}
	placements["description"] = "Fallback Offerings require at least one placement_offerings entry; otherwise the API discards them. An empty placement list without fallbacks clears placement configuration."
	placements["if"] = map[string]any{"anyOf": fallbackFields}
	placements["then"] = map[string]any{"required": []string{"placement_offerings"}, "properties": map[string]any{"placement_offerings": map[string]any{"type": "array", "minItems": 1}}}
	duration := map[string]any{"type": "object", "properties": map[string]any{
		"conversion_rate_percentage":             configField("number", "Expected conversion rate, as a percentage"),
		"daily_enrolled_customers":               configField("integer", "Estimated customers enrolled per day"),
		"minimum_detectable_effect_percentage":   configField("integer", "Minimum detectable effect, as a percentage"),
		"chance_to_win_percentage":               configField("integer", "Required confidence level, as a percentage"),
		"conversion_rate_percentage_is_override": configField("boolean", "Conversion rate was manually overridden"),
		"daily_enrolled_customers_is_override":   configField("boolean", "Daily enrolled count was manually overridden"),
	}}
	secondaryNames := append(append([]string{}, experimentPrimaryMetrics...), "exposed_customers")
	variantDRule := "Requires offering_c_id."
	if !create {
		variantDRule = "Requires offering_c_id or a saved variant c."
	}
	audience := map[string]any{
		"type":        []string{"string", "null"},
		"description": "Audience ID to target. Omit or set null to target all eligible customers. targeting_conditions is no longer supported; create an audience and use its ID instead.",
	}
	fields := map[string]any{
		"display_name":                 configField("string", "Experiment name"),
		"enrollment_percentage":        map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "description": "Percentage of eligible customers to enroll"},
		"offering_a_id":                configField("string", label("a")+" Offering ID"),
		"offering_b_id":                configField("string", label("b")+" Offering ID"),
		"offering_c_id":                configField("string", label("c")+" Offering ID (optional)"),
		"offering_d_id":                configField("string", label("d")+" Offering ID (optional). "+variantDRule),
		"audience_id":                  audience,
		"placements":                   placements,
		"notes":                        configField("string", "Experiment notes"),
		"experiment_type":              configEnum("Experiment type", "introductory_offer", "free_trial_offer", "paywall_design", "price_point", "subscription_duration", "subscription_ordering", "other"),
		"primary_metric":               configEnum("Primary metric", experimentPrimaryMetrics...),
		"secondary_metrics":            map[string]any{"type": "array", "items": configEnum("Secondary metric", secondaryNames...)},
		"enrollment_mode":              configEnum("Enrollment mode", "only_new", "new_and_existing"),
		"experiment_duration_settings": duration,
	}
	if create {
		return map[string]any{"type": "object", "properties": fields, "required": []string{"display_name", "enrollment_percentage", "offering_a_id", "offering_b_id", "primary_metric"}}
	}
	audience["description"] = "Omit to keep current targeting. Set null to clear the audience and any legacy conditions so the experiment targets all eligible customers. A string selects an audience. Targeting can change only on drafts; targeting_conditions is no longer supported."
	audience["examples"] = []any{"aud_123", nil}
	return map[string]any{"type": "object", "properties": fields, "description": "Partial update. Running experiments accept only enrollment_percentage; paused experiments cannot be edited."}
}

func targetingConditionsSchema() map[string]any {
	return map[string]any{
		"type": "array", "description": "Mutually exclusive with audience_id and audience_rules. Conditions are combined as an audience filter. The API stores a new rule's conditions as audience_rules; to change them later, update audience_rules.",
		"items": map[string]any{
			"type": "object", "required": []string{"field", "operator", "value"},
			"properties": map[string]any{
				"field":    configEnum("Target field", "app_config", "app_version", "country", "custom_attribute", "platform", "sdk_version"),
				"operator": configEnum("Use in/not in for arrays; =, !=, >, >=, <, <= for versions", "in", "not in", "=", "!=", ">", ">=", "<", "<="),
				"value":    map[string]any{"type": []string{"string", "integer", "array"}, "items": map[string]any{"type": []string{"string", "integer"}}, "description": "Version string for app_version/sdk_version; array for country/platform/app_config; strings or integers for custom attributes. See field_rules for each field."},
				"context":  configField("string", "Required app ID for app_version; SDK flavor for sdk_version; attribute key for custom_attribute. Omit for other fields."),
			},
			"examples": []map[string]any{
				{"field": "platform", "operator": "in", "value": []string{"ios"}},
				{"field": "app_version", "operator": ">=", "value": "1.2.0", "context": "app1a2b3c4"},
			},
			"field_rules": map[string]any{
				"app_config":       map[string]any{"operators": []string{"in", "not in"}, "value": "array of app IDs"},
				"country":          map[string]any{"operators": []string{"in", "not in"}, "value": "array of uppercase two-letter country codes"},
				"platform":         map[string]any{"operators": []string{"in", "not in"}, "value": "array of lowercase platforms", "values": []string{"amazon", "android", "ios", "macos", "roku", "tvos", "visionos", "watchos", "web"}},
				"custom_attribute": map[string]any{"operators": []string{"in", "not in"}, "value": "array of strings or integers", "context": "required attribute key"},
				"app_version":      map[string]any{"operators": []string{"=", "!=", ">", ">=", "<", "<="}, "value": "semantic version string", "context": "required app ID"},
				"sdk_version":      map[string]any{"operators": []string{"=", "!=", ">", ">=", "<", "<="}, "value": "semantic version string", "context": "required SDK flavor, such as ios, android, flutter, or react-native"},
			},
		},
	}
}
