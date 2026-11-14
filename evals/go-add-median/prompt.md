Add a `Median(values []float64) (float64, error)` function to package
stats. It returns an error for an empty slice, must not reorder the
caller's slice, and averages the two middle values when the length is
even. Add tests for it next to the existing ones.
