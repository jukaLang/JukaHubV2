import re, sys
path = sys.argv[1]
s = open(path, encoding='utf-8', errors='ignore').read()
body = s[s.find('<body'):]
count = 0
for m in re.finditer(r'<[a-zA-Z][^>]{0,300}>', body):
    tag = m.group(0)
    if any(k in tag for k in ['central', 'logo', 'search', 'lang-list', 'langlist', 'footer', 'link-box', 'other-projects', 'bookshelf', 'siteSub', 'bodyText']):
        print(m.start(), tag.replace('\n', ' ')[:240])
        count += 1
        if count >= 70:
            break
print('--- CSS rules ---')
for key in sys.argv[2:]:
    print('==', key)
    n = 0
    chunks = s.split('}')
    for ch in chunks:
        if '{' not in ch:
            continue
        sel, bodyr = ch.rsplit('{', 1)
        sel = sel.strip().split('\n')[-1].strip()
        if key in sel and len(sel) < 300:
            print(sel[:220], '{', bodyr[:320], '}')
            n += 1
            if n >= 30:
                break
