package main

import (
	"errors"
	"io"
	"os"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/alecthomas/kong"
)

const description = `Record, search, and reuse review knowledge across agents.

Each review is one <review-id>.jsonl file in the existing directory named by CROQUIS_DIR. Any actor can continue a review from its ID alone. Recording order, granularity, and review policy are up to you.

With --format json, success writes one JSON envelope to stdout with the command's value in .result, and failure writes one to stderr with .error.`

func main() {
	os.Exit(run(os.Args[1:], os.Getenv("CROQUIS_DIR"), os.Stdout, os.Stderr))
}

func run(args []string, dir string, stdout, stderr io.Writer) int {
	var cli CLI
	answered := false
	parser := kong.Must(&cli,
		kong.Name("croquis"),
		kong.Description(description),
		kong.Vars{"version": version(), "record_types": joinTypes(recordTypes, ",")},
		kong.Writers(stdout, stderr),
		kong.Exit(func(int) { answered = true }),
		kong.Help(printHelp),
		kong.ValueFormatter(describeValueText),
		kong.KindMapper(reflect.Int, kong.MapperFunc(decodeRecordID)),
	)
	ctx, err := parser.Parse(args)
	if answered {
		return 0
	}
	report := Report{}
	if err != nil {
		cli.Format = requestedFormat(args)
		report.Command = attemptedCommand(err, parser.Model.Name)
		report.Failure = &Failure{
			Code: "USAGE_INVALID", Category: categoryUsage, Message: err.Error(),
			Recovery: "Run `croquis --help`, or `croquis <command> --help` for one command.",
		}
	} else {
		report = execute(ctx, dir)
	}
	if err := report.render(cli.Format, stdout, stderr); err != nil {
		return exitCodes[categoryFilesystem]
	}
	return report.exitCode()
}

func execute(ctx *kong.Context, dir string) Report {
	node := ctx.Selected()
	cmd := node.Target.Interface().(command)
	report := Report{Command: node.Name}
	if m, ok := cmd.(interface{ isDryRun() bool }); ok {
		report.DryRun = m.isDryRun()
	}
	if dir == "" {
		report.Failure = &Failure{
			Code: "DIRECTORY_UNSET", Category: categoryEnvironment,
			Message:  "CROQUIS_DIR is not set.",
			Recovery: "Set CROQUIS_DIR to an existing directory shared by the participating agents.",
		}
		return report
	}
	var err error
	if report.Outcome, err = cmd.execute(Store{dir}); err != nil {
		report.Failure = classify(err)
	}
	return report
}

func attemptedCommand(err error, fallback string) string {
	var parseErr *kong.ParseError
	if errors.As(err, &parseErr) {
		if node := parseErr.Context.Selected(); node != nil {
			return node.Name
		}
	}
	return fallback
}

func requestedFormat(args []string) string {
	i := slices.Index(args, "--format")
	if slices.Contains(args, "--format=json") || i >= 0 && i+1 < len(args) && args[i+1] == "json" {
		return "json"
	}
	return "text"
}

func joinTypes(types []RecordType, separator string) string {
	names := make([]string, len(types))
	for i, t := range types {
		names[i] = string(t)
	}
	return strings.Join(names, separator)
}

func version() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		return info.Main.Version
	}
	return "unknown"
}
