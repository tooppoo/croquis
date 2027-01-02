package main

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/alecthomas/kong"
)

type CommandHelp struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Arguments   []ParameterHelp  `json:"arguments,omitempty"`
	Options     []ParameterHelp  `json:"options,omitempty"`
	Returns     string           `json:"returns,omitempty"`
	ExitCodes   map[Category]int `json:"exit_codes,omitempty"`
	Commands    []CommandHelp    `json:"commands,omitempty"`
}

type ParameterHelp struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Required    bool     `json:"required"`
	Repeatable  bool     `json:"repeatable,omitempty"`
	Choices     []string `json:"choices,omitempty"`
	Default     string   `json:"default,omitempty"`
	Env         []string `json:"env,omitempty"`
	AppliesTo   []string `json:"applies_to,omitempty"`
	RequiredFor []string `json:"required_for,omitempty"`
	Description string   `json:"description"`
}

func printHelp(options kong.HelpOptions, ctx *kong.Context) error {
	for _, flag := range ctx.Flags() {
		if flag.Name == "format" && ctx.FlagValue(flag) == "json" {
			node := ctx.Selected()
			if node == nil {
				node = ctx.Model.Node
			}
			help := describe(node)
			if node.Parent == nil {
				help.ExitCodes = exitCodes
			} else {
				help.Options = append(help.Options, describeFlags(ctx.Model.Flags)...)
			}
			return encodeJSON(ctx.Stdout, help)
		}
	}
	return kong.DefaultHelpPrinter(options, ctx)
}

func describe(node *kong.Node) CommandHelp {
	help := CommandHelp{Name: node.Name, Description: node.Help, Options: describeFlags(node.Flags)}
	for _, arg := range node.Positional {
		help.Arguments = append(help.Arguments, describeValue(arg, arg.Name))
	}
	if cmd, ok := node.Target.Interface().(command); ok {
		help.Returns = shape(cmd.resultType())
	}
	for _, child := range node.Children {
		help.Commands = append(help.Commands, describe(child))
	}
	return help
}

func describeFlags(flags []*kong.Flag) []ParameterHelp {
	var out []ParameterHelp
	for _, flag := range flags {
		help := describeValue(flag.Value, "--"+flag.Name)
		help.AppliesTo, help.RequiredFor = typesIn(flag, "applies_to"), typesIn(flag, "required_for")
		out = append(out, help)
	}
	return out
}

func describeValue(v *kong.Value, name string) ParameterHelp {
	t := v.Target.Type()
	help := ParameterHelp{
		Name: name, Required: v.Required, Repeatable: v.IsCumulative(),
		Default: v.Default, Env: v.Tag.Envs, Description: v.Help,
	}
	if help.Repeatable {
		t = t.Elem()
	}
	help.Type = shape(t)
	help.Choices = choices(v)
	return help
}

func choices(v *kong.Value) []string {
	return slices.DeleteFunc(v.EnumSlice(), func(choice string) bool { return choice == "" })
}

func describeValueText(v *kong.Value) string {
	text := kong.DefaultHelpValueFormatter(v)
	if v.Flag == nil {
		return text
	}
	if accepted := choices(v); len(accepted) > 0 {
		text += fmt.Sprintf(" One of: %s.", strings.Join(accepted, ", "))
	}
	if types := typesIn(v.Flag, "applies_to"); types != nil {
		text += fmt.Sprintf(" Applies to: %s.", strings.Join(types, ", "))
	}
	if types := typesIn(v.Flag, "required_for"); types != nil {
		text += fmt.Sprintf(" Required for: %s.", strings.Join(types, ", "))
	}
	return text
}

func shape(t reflect.Type) string {
	switch t {
	case reflect.TypeFor[uuid.UUID]():
		return "UUID"
	case reflect.TypeFor[time.Time]():
		return "datetime"
	}
	switch t.Kind() {
	case reflect.Int:
		return "integer"
	case reflect.Bool:
		return "boolean"
	case reflect.Slice:
		return shape(t.Elem()) + "[]"
	case reflect.Struct:
		var fields []string
		for field := range t.Fields() {
			name, omitempty := strings.CutSuffix(field.Tag.Get("json"), ",omitempty")
			if omitempty {
				name += "?"
			}
			fields = append(fields, name+": "+shape(field.Type))
		}
		return "{" + strings.Join(fields, ", ") + "}"
	default:
		return "string"
	}
}
