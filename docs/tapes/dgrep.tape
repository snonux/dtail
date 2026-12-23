# dgrep: search files of many servers with a regular expression, with
# context lines, a match limit and plain output; then a real regular expression
# (alternatives, any case) over about 170 MB per server, timed; then a search
# through about 540 MB of gzip archives per server, whose progress line shows on the
# terminal while the matches go to a file.
Output dgrep.gif
Source "_settings.tape"

Type "dgrep --servers servers.txt --files logs/app.log --regex 'timeout' --max 1"
Enter
Sleep 3s
Type "dgrep --servers servers.txt --files logs/app.log --regex 'status=503' --before 1 --after 1 --max 1"
Enter
Sleep 4s
Type "dgrep --servers servers.txt --files logs/app.log --regex 'service=search.*status=500' --plain | wc -l"
Enter
Sleep 3s
Type "time dgrep --servers servers.txt --files logs/archive/app-202610.log --regex '(?i)TIMEOUT|status=50[03]' --plain | wc -l"
Enter
Sleep 6s
Type "clear"
Enter
Type "dgrep --servers servers.txt --files 'logs/archive/*.log.gz' --regex 'status=503' > matches.txt"
Enter
Sleep 12s
Type "wc -l matches.txt"
Enter
Sleep 3s
