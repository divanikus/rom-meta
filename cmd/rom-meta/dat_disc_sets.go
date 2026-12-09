package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"rommeta/internal/catalogfold"
	"rommeta/internal/dat"
	"rommeta/internal/platformnames"
)

func runDATDiscSets(args []string) error {
	flags := flag.NewFlagSet("dat disc-sets", flag.ContinueOnError)
	root := flags.String("data-root", ".", "catalog root")
	platform := flags.String("platform", "", "one catalog platform (default: all)")
	history := flags.Bool("history", false, "preview local history cost or record each changed platform on apply")
	apply := flags.Bool("apply", false, "publish unambiguous additions")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: rom-meta dat disc-sets [--data-root <root>] [--platform <name>] [--history] [--apply]")
		flags.PrintDefaults()
	}
	if len(args) == 1 && isHelpArg(args[0]) {
		flags.Usage()
		return nil
	}
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") {
			return fmt.Errorf("use the long option spelling for %q", arg)
		}
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if *apply {
		if _, locked := catalogWriterRoot(append([]string{"dat", "disc-sets"}, args...)); !locked {
			return fmt.Errorf("use --apply to publish additions")
		}
	}
	var stage dat.PlatformStage
	if *history {
		stage = catalogfold.DATStage(context.Background(), *root, "cli", "disc-set", *apply, func(r catalogfold.MutationResult) { printDATRecording(r, *apply) })
	}
	return dat.BackfillDiscSetsWithStage(*root, platformnames.ResolveCLI(*platform), *apply, func(platform string, report dat.DiscSetReport) {
		mode := "preview"
		if *apply {
			mode = "applied"
		}
		fmt.Printf("%s (%s)\n", platform, mode)
		renderDiscSetReport(os.Stdout, report)
	}, stage)
}

func renderDiscSetReport(w io.Writer, report dat.DiscSetReport) {
	if report.Scope != "" {
		fmt.Fprintf(w, "Disc sets: %s", report.Scope)
		if report.Skipped > 0 {
			fmt.Fprintf(w, " (%d skipped releases)", report.Skipped)
		}
		fmt.Fprintln(w)
		return
	}
	if report.Added+report.Unchanged+report.Held+report.Skipped == 0 {
		return
	}
	fmt.Fprintf(w, "Disc sets: %d additions, %d preserved, %d held, %d skipped releases\n", report.Added, report.Unchanged, report.Held, report.Skipped)
	for _, entry := range report.SkipSamples {
		fmt.Fprintf(w, "  %s / %s [%s] %s\n", entry.Card, entry.Name, entry.Status, entry.Reason)
	}
	for _, entry := range report.Entries {
		fmt.Fprintf(w, "  %s / %s / %s [%s] %s\n", entry.Platform, entry.Card, entry.Name, entry.Status, entry.Reason)
		for _, member := range entry.Members {
			slot := fmt.Sprint(member.Slot)
			if member.Slot < 0 {
				slot = member.Token
			}
			fmt.Fprintf(w, "    %s: %s / %s", slot, member.Card, member.Release)
			if member.Evidence != "" && member.Evidence != member.Release {
				fmt.Fprintf(w, " (authority: %s)", member.Evidence)
			}
			fmt.Fprintln(w)
		}
		if entry.Resolve != "" {
			fmt.Fprintf(w, "    Review: %s\n", entry.Resolve)
		}
	}
}
