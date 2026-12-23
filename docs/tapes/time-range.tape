# --time: only the log lines of a time range. Every server finds the range in
# its log of a month (about 170 MB) with a binary search over the timestamps,
# so the search takes a moment; the same range as a dmap query.
Output time-range.gif
Source "_settings.tape"

Type "dgrep --servers servers.txt --files logs/archive/app-202610.log --time '2026-10-14 12:30' --regex timeout --max 1"
Enter
Sleep 4s
Type "time dgrep --servers servers.txt --files logs/archive/app-202610.log --time '2026-10-14 12:30..13:00' \"
Enter
Type "  --regex 'status=50[03]' --plain | wc -l"
Enter
Sleep 4s
Type "clear"
Enter
Type "dmap --servers servers.txt --files logs/archive/app-202610.log --time '2026-10-14 12:30..13:00' \"
Enter
Type "  --query 'from REQUESTS select service,count(*),avg(latency) where status >= 500 group by service'"
Enter
Sleep 5s
