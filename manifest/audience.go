package manifest

import "slices"

// HasAudience reports whether an audience list includes a value. The value
// devops is "Equivalent to operator" (SPEC §4.6), so the two are one, in both
// directions (finding E15). Whoever filters units by audience asks here: the
// query, and the MCP server that checks its answer.
func HasAudience(list []string, value string) bool {
	return slices.ContainsFunc(list, func(entry string) bool { return oneAudience(entry) == oneAudience(value) })
}

func oneAudience(value string) string {
	if value == "devops" {
		return "operator"
	}
	return value
}
