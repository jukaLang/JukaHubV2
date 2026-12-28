path = "docs/JUKALAND.md"
data = open(path, "rb").read().decode("utf-8")
old = ("  By day\r\n"
       "  bunnies hop over the grass; caves and dungeons have fluttering bats; at night\r\n"
       "  slimes bounce after the player. A slime\r\n"
       "  that touches the player takes a heart and knocks them back, and landing on a\r\n"
       "  slime pops it and mends a heart.\r\n")
new = ("  By day\r\n"
       "  bunnies hop over the grass and red beetles crawl after the player; caves and\r\n"
       "  dungeons have fluttering bats; at night\r\n"
       "  slimes bounce after the player. A slime\r\n"
       "  that touches the player takes a heart and knocks them back, and landing on a\r\n"
       "  slime pops it and mends a heart. A beetle that touches the player also takes\r\n"
       "  a heart and knocks them back; landing on a beetle squashes it and bounces\r\n"
       "  the player up.\r\n")
assert old in data, "adventure anchor missing"
data = data.replace(old, new, 1)
old2 = ("  under them; the weather never changes blocks or saves.\r\n")
new2 = ("  under them; the weather never changes blocks or saves. On clear days leaves\r\n"
        "  blow across the view and a few butterflies flap about; on clear nights\r\n"
        "  fireflies blink low over the land. These touches are only drawing: they\r\n"
        "  never change blocks, saves or the session.\r\n")
assert old2 in data, "weather anchor missing"
data = data.replace(old2, new2, 1)
open(path, "wb").write(data.encode("utf-8"))
print("ok")
