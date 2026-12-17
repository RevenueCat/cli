package cli

import (
	"errors"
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
	enabled := bindFlag(cmd, Custom(), "enabled", "", true, f.Bool, f.GetBool)
	hidden := bindFlag(cmd, Ignore(), "server_only", "", false, f.String, f.GetString)
	if f.Lookup("item-id").Usage != "API identifier" || f.Lookup("count").Usage != "number of items" ||
		f.Lookup("item-count") != nil || f.Lookup("server-only") != nil || f.Lookup("enabled") != nil {
		t.Fatal(f.FlagUsages())
	}
	if args := (routeBody{Required: []string{"item_count"}}).flags(cmd); !slices.Equal(args, []string{"--count=1"}) {
		t.Fatal(args)
	}
	if err := cmd.ValidateRequiredFlags(); err == nil || !strings.Contains(err.Error(), "count") {
		t.Fatalf("required rename: %v", err)
	}
	f.BoolP("enabled", "e", true, "enable processing")
	if err := cmd.MarkFlagRequired("enabled"); err != nil {
		t.Fatal(err)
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

func TestFlagChoiceErrors(t *testing.T) {
	for _, tc := range []struct {
		choice flagChoice
		want   string
	}{
		{flagChoice{}, "choose Default"},
		{Ignore(), "cannot ignore required field"},
		{Custom(), "missing custom flag"},
	} {
		cmd := &cobra.Command{}
		f := cmd.Flags()
		field := bindFlag(cmd, tc.choice, "start_date", "", true, f.String, f.GetString)
		if _, err := field.read(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("want %q, got %v", tc.want, err)
		}
		if f.HasFlags() {
			t.Fatal("invalid choice exposed a flag")
		}
	}
}

func TestCustomFlagMustMatchContract(t *testing.T) {
	cmd := &cobra.Command{}
	f := cmd.Flags()
	field := bindFlag(cmd, Custom(), "amount", "", true, f.Int, f.GetInt)
	f.String("amount", "", "amount")
	if _, err := field.read(); err == nil || !strings.Contains(err.Error(), "marked required") {
		t.Fatalf("expected missing required marker, got %v", err)
	}
	if err := cmd.MarkFlagRequired("amount"); err != nil {
		t.Fatal(err)
	}
	if _, err := field.read(); err == nil || !strings.Contains(err.Error(), "int") {
		t.Fatalf("expected type mismatch, got %v", err)
	}
}
