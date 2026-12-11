package app

import "strings"

// carryTUIFile makes the host's global --file work for the TUI extension. The
// dispatcher consumes its own global flags before the command word, so
// `assetlist --file X tui` would otherwise start the TUI on the default file.
// The value is moved after the command word as the extension's own --file. An
// explicit --file after `tui` wins and is left alone.
func carryTUIFile(args []string) []string {
	command := -1
	file := ""
	drop := make([]bool, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return args
		}
		if arg != "-" && !strings.HasPrefix(arg, "-") {
			command = i
			break
		}
		name, value, hasValue := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		if name != "file" {
			continue
		}
		if hasValue {
			file = value
			drop[i] = true
			continue
		}
		drop[i] = true
		if i+1 < len(args) {
			i++
			file = args[i]
			drop[i] = true
		}
	}
	if command < 0 || args[command] != "tui" || file == "" {
		return args
	}
	for _, arg := range args[command+1:] {
		if arg == "--" {
			break
		}
		if arg == "--file" || strings.HasPrefix(arg, "--file=") {
			return args
		}
	}
	out := make([]string, 0, len(args)+2)
	for i := 0; i < command; i++ {
		if !drop[i] {
			out = append(out, args[i])
		}
	}
	out = append(out, args[command], "--file", file)
	out = append(out, args[command+1:]...)
	return out
}
