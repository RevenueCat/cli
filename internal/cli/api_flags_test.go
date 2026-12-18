package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestListFlagChoices(t *testing.T) {
	op := ListChartAnnotationsFlags{StartDate: Rename("from"), EndDate: Ignore()}.Binding()
	cmd := &cobra.Command{}
	read := op.Flags(cmd)
	if cmd.Flags().Lookup("start-date") != nil || cmd.Flags().Lookup("end-date") != nil {
		t.Fatal(cmd.Flags().FlagUsages())
	}
	if err := cmd.ParseFlags([]string{"--from", "2026-01-02"}); err != nil {
		t.Fatal(err)
	}
	input, err := read()
	if err != nil || input.StartDate == nil || input.StartDate.String() != "2026-01-02" || input.EndDate != nil {
		t.Fatalf("unexpected query %#v, error %v", input, err)
	}
	if err := cmd.Flags().Set("from", "bad"); err != nil {
		t.Fatal(err)
	}
	if _, err := read(); err == nil || !strings.Contains(err.Error(), "--from must be YYYY-MM-DD") {
		t.Fatalf("expected the public name in the date error, got %v", err)
	}
}

func TestValidateWithoutGeneratedFlags(t *testing.T) {
	var flags inputFlags[struct{}]
	want := errors.New("rejected")
	read := flags.bind(&cobra.Command{}, func(struct{}) error { return want })
	if _, err := read(); !errors.Is(err, want) {
		t.Fatalf("expected validation error, got %v", err)
	}
}

func TestFlagChoices(t *testing.T) {
	cmd := &cobra.Command{}
	f := cmd.Flags()
	id := bindFlag(cmd, Default(), "item_id", "API identifier", false, f.String, f.GetString)
	count := bindFlag(cmd, Rename("count").Help("number of items"), "item_count", "", true, f.Int, f.GetInt)
	enabled := bindFlag(cmd, Custom(func(c *cobra.Command) {
		c.Flags().BoolP("enabled", "e", true, "enable processing")
		_ = c.MarkFlagRequired("enabled")
	}), "enabled", "", true, f.Bool, f.GetBool)
	hidden := bindFlag(cmd, Ignore(), "server_only", "", false, f.String, f.GetString)
	if f.Lookup("item-id").Usage != "API identifier" || f.Lookup("count").Usage != "number of items" ||
		f.Lookup("item-count") != nil || f.Lookup("server-only") != nil || f.Lookup("enabled") == nil {
		t.Fatal(f.FlagUsages())
	}
	if args := (routeBody{Required: []string{"item_count"}}).flags(cmd); !slices.Equal(args, []string{"--count=1"}) {
		t.Fatal(args)
	}
	if err := cmd.ValidateRequiredFlags(); err == nil || !strings.Contains(err.Error(), "count") {
		t.Fatalf("required rename: %v", err)
	}
	if err := cmd.ParseFlags([]string{"--count=0", "-e=false"}); err != nil {
		t.Fatal(err)
	}
	if err := cmd.ValidateRequiredFlags(); err != nil {
		t.Fatal(err)
	}
	if v, err := count.read(); err != nil || v == nil || *v != 0 {
		t.Fatalf("count: %v %v", v, err)
	}
	if v, err := enabled.read(); err != nil || v == nil || *v {
		t.Fatalf("enabled: %v %v", v, err)
	}
	for _, field := range []boundFlag[string]{id, hidden} {
		if v, err := field.read(); err != nil || v != nil {
			t.Fatalf("%s: %v %v", field.name, v, err)
		}
	}
}

func TestInvalidFlagChoicesFailAtConstruction(t *testing.T) {
	bind := func(choice flagChoice) {
		cmd := &cobra.Command{}
		f := cmd.Flags()
		bindFlag(cmd, choice, "amount", "", true, f.Int, f.GetInt)
	}
	for want, build := range map[string]func(){
		"invalid CLI flag name":               func() { Rename("") },
		"choose Default":                      func() { bind(flagChoice{}) },
		"cannot ignore required field amount": func() { bind(Ignore()) },
		"Custom requires":                     func() { Custom(nil) },
		"missing custom flag --amount":        func() { bind(Custom(func(*cobra.Command) {})) },
		"must be marked required": func() {
			bind(Custom(func(c *cobra.Command) { c.Flags().Int("amount", 0, "") }))
		},
		"invalid custom flag --amount": func() {
			bind(Custom(func(c *cobra.Command) {
				c.Flags().String("amount", "", "")
				_ = c.MarkFlagRequired("amount")
			}))
		},
		"unsupported optional field metadata": func() { Default().requireIgnore("metadata") },
	} {
		t.Run(want, func(t *testing.T) {
			defer func() {
				if got := recover(); !strings.Contains(fmt.Sprint(got), want) {
					t.Fatalf("panic = %v, want %q", got, want)
				}
			}()
			build()
		})
	}
	Ignore().requireIgnore("metadata")
}

func TestWorkflowFlagSources(t *testing.T) {
	cmd := &cobra.Command{Use: "transfer"}
	cmd.Flags().String("config", "", "JSON input")
	var destination string
	cmd.Flags().StringVar(&destination, "to", "", "destination")
	TransferCustomerDataFlags{TargetCustomerID: Handwritten("to"), AppIds: Handwritten("config")}.Register(cmd)
	if err := cmd.ParseFlags([]string{"--to", "cust_2"}); err != nil || destination != "cust_2" {
		t.Fatalf("destination = %q, err = %v", destination, err)
	}
	if cmd.Flags().Lookup("target-customer-id") != nil || cmd.Flags().Lookup("app-ids") != nil || cmd.Flags().Lookup("to").Usage != "destination" {
		t.Fatal(cmd.Flags().FlagUsages())
	}
	if err := cmd.ValidateRequiredFlags(); err != nil {
		t.Fatalf("workflow must be able to prompt: %v", err)
	}
	if got := cmd.Annotations[manualOperationsAnnotation]; got != "transfer-customer-data" {
		t.Fatal(got)
	}
}

func TestWorkflowFlagSourceErrors(t *testing.T) {
	for want, flags := range map[string]TransferCustomerDataFlags{
		"cannot ignore required field": {TargetCustomerID: Ignore(), AppIds: Ignore()},
		"missing --config":             {TargetCustomerID: Handwritten("config"), AppIds: Ignore()},
		"choose Handwritten or Ignore": {TargetCustomerID: Default(), AppIds: Ignore()},
	} {
		t.Run(want, func(t *testing.T) {
			defer func() {
				if got := recover(); !strings.Contains(fmt.Sprint(got), want) {
					t.Fatalf("panic = %v, want %q", got, want)
				}
			}()
			flags.Register(&cobra.Command{Use: "transfer"})
		})
	}
}
