#!/usr/bin/env python3
"""Gives the Sudoku app the settings a player leaves behind.

The app opens on the game type it saved under `lastChosenGameType` and the
difficulty it saved under `lastChosenDifficulty` (MainActivity.onCreate reads
them from the default SharedPreferences: `lastChosenGameType` defaults to
Default_9x9, `lastChosenDifficulty` to "Moderate"). This writes that file, in
Android's own XML shape, into the data directory the run uses, so the run
starts as a player who last chose the type and difficulty it asks for -- and
the app's generator fills those levels first.

It also writes the app's database with three ready levels for that type and
difficulty. The generator still runs its job in the background, but the menu's
new-game button does not depend on a fresh puzzle being generated in time:
the first generated puzzle can take longer than the test's menu tap on a busy
host. The board is a 6x6 Easy level with an empty cell 0 where 4 is valid.

usage: sudoku-prefs.py <data-root> [GameType] [GameDifficulty]
"""
import os
import sys

root = sys.argv[1] if len(sys.argv) > 1 else "."
game_type = sys.argv[2] if len(sys.argv) > 2 else "Default_6x6"
difficulty = sys.argv[3] if len(sys.argv) > 3 else "Easy"

folder = os.path.join(root, "shared_prefs")
os.makedirs(folder, exist_ok=True)
path = os.path.join(folder, "org.secuso.privacyfriendlysudoku_preferences.xml")
xml = (
    "<?xml version='1.0' encoding='utf-8' standalone='yes' ?>\n"
    "<map>\n"
    '    <string name="lastChosenGameType">' + game_type + "</string>\n"
    '    <string name="lastChosenDifficulty">' + difficulty + "</string>\n"
    "</map>\n"
)
with open(path, "w") as f:
    f.write(xml)
print("prefs: " + path)
print(xml)

# The runtime's database file. Three copies of the same level mirror the three
# levels the app keeps for a type and difficulty; cell 0 is empty, row 0 has a
# 5, and column 0 has 5 and 6, so 4 is a valid choice for cell 0.
puzzle = "000005000000601003003020500032030501"
db_folder = os.path.join(root, "databases")
os.makedirs(db_folder, exist_ok=True)
db_path = os.path.join(db_folder, "Database.db")
parts = ["androidrt-db 1\n", "V 2\n", "T levels\n", "C _id\n",
         "C level_difficulty\n", "C level_gametype\n", "C level_puzzle\n", "K 0\n"]
for i in range(1, 4):
    parts += ["R\n", "S %d\n" % i, "S " + difficulty + "\n",
              "S " + game_type + "\n", "S " + puzzle + "\n"]
parts += ["T ds_levels\n", "C _id\n", "C level_difficulty\n", "C level_gametype\n",
          "C level_puzzle\n", "C ds_hints_used\n", "C ds_time_needed\n", "K 0\n"]
with open(db_path, "w", newline="\n") as f:
    f.write("".join(parts))
print("db: " + db_path)
