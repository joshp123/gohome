package core

import "fmt"

// RequireCompiled reports a configured plugin that this build does not contain.
func RequireCompiled(compiled []Plugin, configuredIDs []string) error {
	compiledIDs := make(map[string]bool, len(compiled))
	for _, plugin := range compiled {
		compiledIDs[plugin.ID()] = true
	}
	for _, id := range configuredIDs {
		if !compiledIDs[id] {
			return fmt.Errorf("plugin %q is configured but not compiled into this build", id)
		}
	}
	return nil
}
