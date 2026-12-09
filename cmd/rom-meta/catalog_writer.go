package main

import "strings"

// Resolve the local reader's data root for the lifetime of a command.
// Servers take request-scoped leases. Metadata transactions and history have separate
// preview and apply phases and must never upgrade a shared lease in place.
func catalogReaderRoot(args []string) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	root := "."
	switch args[0] {
	case "catalog":
		if len(args) > 1 && (args[1] == "history" || args[1] == "migrate" || args[1] == "disc-apply" || args[1] == "edition-apply") {
			return "", false
		}
	case "init", "validate":
		for _, arg := range args[1:] {
			if isHelpArg(arg) {
				return "", false
			}
			if !strings.HasPrefix(arg, "-") {
				root = arg
			}
		}
		return root, true
	case "dat":
		if len(args) > 1 && args[1] == "plan" {
			return "", false
		}
	case "fetch", "gamelist", "scummvm", "sources":
	default:
		// Export and platform listing resolve local vs remote after parsing.
		return "", false
	}
	for i := 1; i < len(args); i++ {
		flag, value, inline := strings.Cut(args[i], "=")
		if flag == "--data-root" || flag == "-data-root" {
			if !inline && i+1 < len(args) {
				i++
				value = args[i]
			}
			root = value
		}
	}
	return root, true
}

// Hold one root lock for actual CLI catalog writes, including index publication.
// Read-only previews and frontend exports never acquire it.
func catalogWriterRoot(args []string) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	switch args[0] {
	case "catalog", "fetch", "dat", "gamelist", "scummvm", "launchbox":
	default:
		return "", false
	}
	// Inspect is read-only. Backup management, metadata transactions and history reversal own their locks.
	if len(args) > 1 && args[0] == "catalog" && (args[1] == "backups" || args[1] == "history" || args[1] == "inspect" || args[1] == "migrate" || args[1] == "disc-apply" || args[1] == "edition-apply") {
		return "", false
	}
	root := "."
	apply := false
	for i, arg := range args {
		if isHelpArg(arg) {
			return "", false
		}
		if arg == "--apply" || arg == "--apply=true" || arg == "--interactive" || arg == "--interactive=true" {
			apply = true
		}
		if strings.HasPrefix(arg, "--data-root=") {
			root = strings.TrimPrefix(arg, "--data-root=")
		}
		if arg == "--data-root" && i+1 < len(args) {
			root = args[i+1]
		}
	}
	return root, apply
}
