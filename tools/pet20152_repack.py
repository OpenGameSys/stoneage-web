# 闪帖伊诺斯（101819）换皮 560 帧打包：v5 成品（148x210 RGBA）→ rgba 新页 → images/0083.json 条目替换
# 图号 340859~341418 不变（动画引用不动），只换条目的 set/page/x/y/w/h/ox/oy。
# ox/oy 从新帧内容 bbox 重算：ox = 左-76, oy = 顶-130（画布锚点 76,130 = 脚底）。
import json, os
from PIL import Image
import numpy as np
A = '/mnt/data/stoneage-web/repo/assets'
SRC = '/mnt/data/stoneage-web/pet20152_frames/_spot_out_v5'
CHUNK = 83
BASE, END = 340859, 341418
ANCHOR = (76, 130)

frames = []
for iid in range(BASE, END + 1):
    frames.append((iid, Image.open(f'{SRC}/{iid}.png').convert('RGBA')))
print('帧数', len(frames))

# 简单行式 packing 进 1024x1024 页（同 ride_recolor.py 的排法）
PAGE_W, PAGE_H = 1024, 1024
pages, page_no, cur, cx, cy, rowh = {}, 500, None, 0, 0, 0
entries = []
def flush():
    global cur, cx, cy, rowh, page_no
    if cx > 0 or cy > 0:
        pages[page_no] = cur.crop((0, 0, PAGE_W, cy + rowh))
    cur = Image.new('RGBA', (PAGE_W, PAGE_H), (0, 0, 0, 0))
    cx = cy = 0; rowh = 0; page_no += 1
cur = Image.new('RGBA', (PAGE_W, PAGE_H), (0, 0, 0, 0))
for iid, im in frames:
    w, h = im.size
    if cx + w > PAGE_W:
        cy += rowh; cx = 0; rowh = 0
    if cy + h > PAGE_H:
        flush()
    cur.alpha_composite(im, (cx, cy))
    entries.append((iid, page_no, cx, cy, w, h))
    cx += w; rowh = max(rowh, h)
flush()
print('新页', len(pages), '页号', sorted(pages)[:3], '...', sorted(pages)[-1])

os.makedirs(A + '/pages/rgba', exist_ok=True)
for no, im in pages.items():
    im.save(A + '/pages/rgba/%05d.webp' % no, 'WEBP', lossless=True)

# 更新 images/0083.json 的 560 条目
p = A + '/images/%04d.json' % CHUNK
d = json.load(open(p))
img = d['img']
new_entries = {}
for iid, page, x, y, w, h in entries:
    arr = np.array(pages[page].crop((x, y, x + w, y + h)))
    fg = arr[..., 3] > 0
    ys, xs = np.where(fg)
    ox, oy = int(xs.min()) - ANCHOR[0], int(ys.min()) - ANCHOR[1]
    new_entries[iid - CHUNK * 4096] = [1, page, x, y, w, h, ox, oy, w, h]
    print(iid, new_entries[iid - CHUNK * 4096]) if iid in (BASE, BASE+1, END) else None
changed = 0
for ix, e in new_entries.items():
    img[ix] = e; changed += 1
json.dump(d, open(p, 'w'))
print('条目更新', changed)
