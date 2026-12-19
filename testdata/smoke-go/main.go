// Package smoke is a deliberately tiny Go module. gha's own CI calls the shared
// ci-go.yml workflow against it, so a change to that workflow is exercised
// (gofmt, vet, race tests, govulncheck) before any other repository picks it up.
package smoke

// Add exists so there is something to test.
func Add(a, b int) int { return a + b }
