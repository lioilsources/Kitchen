#!/usr/bin/env python3
"""Add a batch of restaurants to the shared Prague dish catalog.

Usage (from repo root): python3 tools/menubatch.py <data.py>
data.py defines R = [(slug, title, source, new_items, existing)], see the loop below for the tuple layout.
Appends new dishes to menus/praha/dishes.yaml, photo prompts to art/praha/README.md,
adds aliases to existing dishes and writes menus/praha/<slug>.yaml.
"""
import re, json, sys
G, T, S, D = 'gril', 'teple', 'studena', 'dezert'
CAT = 'menus/praha/dishes.yaml'
ART = 'art/praha/README.md'
q = lambda a: json.dumps(a, ensure_ascii=False)

# usage: python3 addbatch.py <data.py>  (data.py defines R, using G,T,S,D)
exec(open(sys.argv[1]).read())
cat = open(CAT).read()
art = open(ART).read()
skus = set(re.findall(r'\{sku: ([a-z0-9-]+),', cat))

def add_alias(sku, names):
    global cat
    lines = cat.split('\n')
    for i, l in enumerate(lines):
        if re.search(r'\{sku: %s,' % re.escape(sku), l):
            have = set(re.findall(r'"((?:[^"\\]|\\.)*)"', l))
            new = [n for n in names if n not in have and q(n)[1:-1] not in have]
            if new:
                lines[i] = l.replace('aliases: [', 'aliases: [%s, ' % ', '.join(q(n) for n in new), 1)
            cat = '\n'.join(lines)
            return
    sys.exit('missing ' + sku)

counts = {}
for slug, title, src, new, existing in R:
    block = ['  # --- %s (%s) ---' % (title, src)]
    for it in new:
        sku, name, st, prep, course, emo, al, (o, f, m, g), subj, *p90 = it
        assert sku not in skus, sku
        skus.add(sku)
        pp = f', prep_p90: {p90[0]}' if p90 else ''
        block.append(f'  - {{sku: {sku}, name: {name}, station: {st}, prep: {prep}{pp}, course: {course}, emoji: "{emo}", image: {sku}.jpg, aliases: [{", ".join(q(a) for a in al)}], say: {{one: {o}, few: {f}, many: {m}, gender: {g}}}}}')
        art = art.rstrip('\n') + f'\n| {sku} | {subj} |\n'
    cat = cat.rstrip('\n') + '\n' + '\n'.join(block) + '\n'
    for sku, al in existing:
        add_alias(sku, al)
    menu = [it[0] for it in new] + [s for s, _ in existing]
    head = open('menus/praha/umateje.yaml').read()
    head = re.sub(r'^# .*\n#   make run.*\n', '', head)
    head = re.sub(r'data_file: "[^"]*"', f'data_file: "{slug}.db"', head)
    head = re.sub(r'menu:\n(?:  - \{sku: [^}]*\}\n)+', 'menu:\n' + ''.join(f'  - {{sku: {s}}}\n' for s in menu), head)
    open(f'menus/praha/{slug}.yaml', 'w').write(f'# {title}: menu restaurace ze společného katalogu menus/praha/dishes.yaml (zdroj: {src}).\n#   make run CONFIG=menus/praha/{slug}.yaml\n' + head)
    counts[slug] = (len(new), len(menu))
open(CAT, 'w').write(cat)
open(ART, 'w').write(art)
print(counts, len(skus))
