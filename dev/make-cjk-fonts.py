#!/usr/bin/env python3
"""Makes the small Chinese and Japanese fonts that come with DVR Viewer.

The app's text is fixed, so each font only needs the characters its translation uses
(a few hundred), which makes it 100-300 KB instead of 10-17 MB. Run this after changing
the zh-Hans, zh-Hant or ja translation:

    pip install fonttools brotli
    python3 dev/make-cjk-fonts.py /path/to/NotoSansSC[wght].ttf /path/to/NotoSansTC[wght].ttf /path/to/NotoSansJP[wght].ttf

The fonts come from https://github.com/google/fonts (ofl/notosanssc, notosanstc, notosansjp)
under the SIL Open Font License, which allows cutting them down; the license is copied
next to the result. The script also writes coverage.txt, which dev/check-i18n.js uses to
make sure no character of a translation is missing from its font.
"""
import os, re, sys
from fontTools import subset
from fontTools.ttLib import TTFont

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..')
I18N = os.path.join(ROOT, 'dvr', 'web', 'i18n')
OUT = os.path.join(I18N, 'fonts')

# font name -> (translation file, the language's own name shown in every language's list,
# plus the characters the browser itself uses in dates: weekdays, months, morning/afternoon)
FONTS = {
    'sc': ('zh-Hans.js', '简体中文' + '年月日周星期一二三四五六上午下时分秒'),
    'tc': ('zh-Hant.js', '繁體中文' + '年月日週星期一二三四五六上午下時分秒'),
    'jp': ('ja.js', '日本語' + '年月日火水木金土曜午前後時分秒'),
}

def chars_of(path, extra):
    text = open(path, encoding='utf-8').read()
    # The messages only (strings in double quotes), not the comments around them.
    msgs = ''.join(re.findall(r'"((?:[^"\\]|\\.)*)"', text))
    cs = {c for c in msgs + extra if ord(c) > 0x7f}
    return ''.join(sorted(cs))

def main(srcs):
    if len(srcs) != 3:
        sys.exit(__doc__)
    os.makedirs(OUT, exist_ok=True)
    cover = []
    for (name, (js, own)), src in zip(FONTS.items(), srcs):
        chars = chars_of(os.path.join(I18N, js), own)
        opts = subset.Options()
        opts.flavor = 'woff2'
        opts.layout_features = ['*']
        opts.name_IDs = ['*']
        opts.notdef_outline = True
        f = TTFont(src)
        s = subset.Subsetter(opts)
        s.populate(text=chars)
        s.subset(f)
        out = os.path.join(OUT, f'dvr-cjk-{name}.woff2')
        f.flavor = 'woff2'
        f.save(out)
        have = {chr(c) for c in f.getBestCmap()}
        missing = [c for c in chars if c not in have]
        if missing:
            print(f'{name}: the font has no glyph for {"".join(missing)}', file=sys.stderr)
        cover.append(f'{name} {"".join(c for c in chars if c in have)}')
        print(f'{name}: {len(chars)} characters, {os.path.getsize(out) // 1024} KB')
    with open(os.path.join(OUT, 'coverage.txt'), 'w', encoding='utf-8') as fh:
        fh.write('\n'.join(cover) + '\n')

if __name__ == '__main__':
    main(sys.argv[1:])
