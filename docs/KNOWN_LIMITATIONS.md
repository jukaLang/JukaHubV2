# Known limitations

This page collects recurring problems and their current status. Please read
it before opening a new issue.

## GLIBCXX requirements

Some emulator cores need a newer `libstdc++` than the stock firmware provides.
JukaHub ships a private glibc for these cases. If a core fails with a
`GLIBCXX_... not found` error, the launch card names the missing symbol and
the file that lacks it.

## Known emulator core crashes

A small set of cores crash on specific systems. These are tracked per core in
the launch details. Check the existing issues before reporting a duplicate.

## SD card speed

Slow SD cards cause write stalls and longer launch times. Use a card rated
for random read/write. JukaHub coalesces writes and flushes playtime on exit
to reduce stalls.

## Reporting issues

If your problem matches one above, add the details from the issue template:
device model, firmware version, JukaHub build date, and a log excerpt.
