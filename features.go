package vmbench

// FeatureCompare gates every client-side compare surface: the `vmbench compare`
// CLI command, `vmbench history compare`, and the TUI compare menu, picker,
// help sections, and -compare-a/-compare-b flags. Disabled on the client so
// CLI/TUI stay focused on single-host benchmarking and 1-click sharing, while
// retaining the `checkupcompare` and `report` diff packages for server-side
// web comparison (bench.bestcheapvps.org).
const FeatureCompare = false
