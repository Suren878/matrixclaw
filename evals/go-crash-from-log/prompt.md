Our service crashed at startup; the output it printed is in panic.txt.
Find the cause and fix it so that a malformed line in the config is
reported as an error from `config.Parse` instead of crashing. Add a
regression test.
