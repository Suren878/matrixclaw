Add a `ctx context.Context` first parameter to `jobs.Run` and to every
function in package jobs that it calls, and pass it down. `Run` must return
`ctx.Err()` before doing any work when the context is already done.
Update every caller, including main.go and the tests.
