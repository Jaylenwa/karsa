// Package permission owns tool permission decisions.
//
// The engine composes explicit rules, workspace boundaries, tool permission
// specs, and profile policy into one ordered decision pipeline. It does not
// execute tools, wait for user approval, mutate settings, or expand sandbox
// access. Those responsibilities belong to callers and lower-level guards.
package permission
