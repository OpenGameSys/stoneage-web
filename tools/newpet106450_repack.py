#!/usr/bin/env python3
"""用 pet20152 的 560 张 AI 成品帧创建新宠物（形象号 106450）：
   帧 → rgba 页 500~523 → 图号 1253616~1254175（chunk 306）→ anim/106450.json
   动画表用 _meta.json 的原版 56 组结构 + 全 blend（帧数方案：按 12-16 帧数建议表减帧）。
   原 20152 保持原版不动。"""
import json, os
from PIL import Image
import numpy as np

A='/mnt/data/stoneage-web/repo/assets'
SRC='/mnt/share_materials/game/pet20152_frames/frames_out'
META='/mnt/share_materials/game/pet20152_frames/_meta.json'   # 原版 56 组动作帧序
PET_ID=106450
IMG_BASE=1253616                       # chunk 306 连续空段起点
PAGE_START=500
ANCHOR=(76,130)

# 帧数方案（12-16 建议表）：type→k（None=不减）；循环动作环形 DP、时序动作保序 DP 选帧在后面做
PLAN={3:3, 4:6, 0:8, 2:5, 1:1, 9:3, 10:1}

# ── 1) 打包 560 帧进页 ──
files=sorted(int(f.split('/')[-1].split('.')[0]) for f in os.listdir(SRC) if f.endswith('.png') and f.split('/')[-1].split('.')[0].isdigit())
assert len(files)==560, f'期望 560 张，实际 {len(files)}'
# 内容 bbox 与 ox/oy（脚底锚点）
meta=json.load(open('/mnt/data/stoneage-web/repo/assets/meta_src_20152.json')) if os.path.exists('/mnt/data/stoneage-web/repo/assets/meta_src_20152.json') else json.load(open(META))
frames_meta={f['id']: f for f in meta['frames']}
PAGE_W,PAGE_H=1024,1024
pages={}; page_no=PAGE_START
entries=[]   # (img_id, page, x, y, w, h, ox, oy)
cur=Image.new('RGBA',(PAGE_W,PAGE_H),(0,0,0,0)); cx=cy=rowh=0
def flush():
    global cur,cx,cy,rowh,page_no
    if cx>0 or cy>0:
        h=cy+rowh
        pages[page_no]=cur.crop((0,0,PAGE_W,h))
    cur=Image.new('RGBA',(PAGE_W,PAGE_H),(0,0,0,0)); cx=cy=0; rowh=0; page_no+=1
for n,src_id in enumerate(files):
    im=Image.open(f'{SRC}/{src_id}.png').convert('RGBA')
    w,h=im.size   # 148x210
    a=np.array(im)
    ys,xs=np.where(a[...,3]>0)
    ox=int(xs.min())-ANCHOR[0]; oy=int(ys.min())-ANCHOR[1]
    if cx+w>PAGE_W:
        cy+=rowh; cx=0; rowh=0
    if cy+h>PAGE_H:
        flush()
    cur.alpha_composite(im,(cx,cy))
    entries.append((IMG_BASE+n, page_no, cx, cy, w, h, ox, oy))
    cx+=w; rowh=max(rowh,h)
flush()
os.makedirs(f'{A}/pages/rgba',exist_ok=True)
for no,im in pages.items():
    im.save(f'{A}/pages/rgba/{no:05d}.webp','WEBP',lossless=True)
print(f'页 {PAGE_START}~{page_no-1} 共 {len(pages)} 个')

# ── 2) 写 images/306.json（chunk 306）──
d=json.load(open(f'{A}/images/306.json'))
base=d['base']; img=d['img']
for gid,page,x,y,w,h,ox,oy in entries:
    ix=gid-base
    assert img[ix] is None, f'图号 {gid} 已占用!'
    img[ix]=[1,page,x,y,w,h,ox,oy,w,h]
json.dump(d, open(f'{A}/images/306.json','w'))
print(f'images/306.json: {len(entries)} 条目写入（图号 {IMG_BASE}~{IMG_BASE+559}）')

# ── 3) 动画表：原版帧序映射到新图号 + blend ──
old=json.load(open(META))
# 原版帧序：_meta actions 里 frames 是 [图号,0,0,freeze]。原版图号 340859+i 对应新图号 IMG_BASE+i
def new_id(old_no): return IMG_BASE + (old_no-340859)
acts=[]
for a in old['actions']:
    nf=len(a['frames'])
    k=PLAN.get(a['type'])
    frames=[[new_id(f[0]),0,0,0] for f in a['frames']]
    if k and k<nf:
        # 简单选帧：保序均匀抽样（时序）或环形均匀（循环）；先均匀抽样，粗粒度即可（一致性数据已证明差异主要在生成侧）
        step=nf/k
        idx=[min(nf-1,round(i*step)) for i in range(k)]
        # 去重
        seen=[]; 
        for i in idx:
            if i not in seen: seen.append(i)
        frames=[frames[i] for i in seen]
        ticks=max(1, round(a['ticks']*nf/len(frames)))
    else:
        ticks=a['ticks']
    act={'dir':a['dir'],'type':a['type'],'ticks':ticks,'frames':frames,'blend':True}
    if a.get('freeze'): act['freeze']=a['freeze']
    acts.append(act)
anim={'id':PET_ID,'pages':[f'rgba/{p:05d}' for p in sorted(pages)],'actions':acts}
json.dump(anim, open(f'{A}/anim/{PET_ID}.json','w'))
print(f'anim/{PET_ID}.json: {len(acts)} 动作, 帧引用 {sum(len(a["frames"]) for a in acts)}')
