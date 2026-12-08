#!/usr/bin/env python3
"""Gives the Sudoku app the settings a player leaves behind.

The app opens on the game type it saved under `lastChosenGameType` and the
difficulty it saved under `lastChosenDifficulty` (MainActivity.onCreate reads
them from the default SharedPreferences: `lastChosenGameType` defaults to
Default_9x9, `lastChosenDifficulty` to "Moderate"). This writes that file, in
Android's own XML shape, into the data directory the run uses, so the run
starts as a player who last chose the type and difficulty it asks for -- and
the app's generator fills those levels first.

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
