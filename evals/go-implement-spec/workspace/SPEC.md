# textstats

Implement every function in package `textstats` (their doc comments say
what each returns) and the command in `main.go`.

- `words.go`: `WordCount`, `UniqueWords`
- `lines.go`: `LineCount`, `LongestLine`
- `letters.go`: `VowelCount`, `IsPangram`
- `main.go`: `go run . FILE` prints one line
  `words=<WordCount> lines=<LineCount> vowels=<VowelCount> pangram=<true|false>`
  for the file's text, and exits with status 1 and a message on stderr
  when the file cannot be read.

Every function needs a unit test in package `textstats`.
