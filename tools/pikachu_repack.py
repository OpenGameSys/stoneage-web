#!/usr/bin/env python3
"""用共享目录 pikachu_frames 的两套帧（全帧 656 / 减帧 216）创建两只新宠物：
   宠物A = 形象 106451（全帧），宠物B = 形象 106452（减帧）
   帧 → rgba 页 → 图号（chunk 306 从 1254176 起）→ anim/106451.json、anim/106452.json
   方向映射：dir0=front,1=downLeft,2=left,3=upLeft,4=back,5=upRight,6=right,7=downRight
   动作映射：type0=attack,1=hit,2=death,3=stand,4=walk,9=idle,10=defend
   两只都不动 106450 与任何原版资源。"""
import json, os
from PIL import Image
import numpy as np

A='/mnt/data/stoneage-web/repo/assets'
SRC='/mnt/share_materials/game/pikachu_frames'
ANCHOR=(76,130)
DIR_MAP={0:'front',1:'downLeft',2:'left',3:'upLeft',4:'back',5:'upRight',6:'right',7:'downRight'}
# 原版动作 type → 素材动作名 + ticks（参考原版 101819 节奏：攻击 5、死亡、站立 4、走路 5 等，按 106450 表）
TYPES={0:('attack',None),1:('hit',None),2:('death',None),3:('stand',None),4:('walk',None),9:('idle',None),10:('defend',None)}
# ticks 参考 106450（减帧表 ticks 反比放大）：攻击 12、死亡 18、站立 60、走路 10、受击 10、待机 20、防御 10（估，播放节奏后续可调）
TICKS={0:12, 1:10, 2:18, 3:60, 4:10, 9:20, 10:10}

PETS=[
    dict(PET_ID=106451, SET='frames_full',  IMG_BASE=1254176, PAGE_START=524),
    dict(PET_ID=106452, SET='frames_reduced', IMG_BASE=1254832, PAGE_START=560),
]

def pack_frames(pet):
    """读一个套件的所有帧，打包进 rgba 页，返回 entries=[(图号,动作,方向,帧序)]"""
    counts=json.load(open(f'{SRC}/manifest.json'))['full_counts' if 'full' in pet['SET'] else 'reduced_counts']
    entries=[]; img=pet['IMG_BASE']
    PAGE_W,PAGE_H=1024,1024
    pages={}; page_no=pet['PAGE_START']
    cur=Image.new('RGBA',(PAGE_W,PAGE_H),(0,0,0,0)); cx=cy=rowh=0
    def flush():
        nonlocal cur,cx,cy,rowh,page_no
        if cx>0 or cy>0:
            h=cy+rowh
            pages[page_no]=cur.crop((0,0,PAGE_W,h))
        cur=Image.new('RGBA',(PAGE_W,PAGE_H),(0,0,0,0)); cx=cy=0; rowh=0; page_no+=1
    for t,(aname,_) in TYPES.items():
        for d,dname in DIR_MAP.items():
            fs=sorted(f for f in os.listdir(f'{SRC}/{pet["SET"]}/{aname}/{dname}') if f.endswith('.png'))
            for f in fs:
                im=Image.open(f'{SRC}/{pet["SET"]}/{aname}/{dname}/{f}').convert('RGBA')
                w,h=im.size
                a=np.array(im)
                ys,xs=np.where(a[...,3]>0)
                ox=int(xs.min())-ANCHOR[0]; oy=int(ys.min())-ANCHOR[1]
                if cx+w>PAGE_W:
                    cy+=rowh; cx=0; rowh=0
                if cy+h>PAGE_H:
                    flush()
                cur.alpha_composite(im,(cx,cy))
                entries.append(dict(id=img, page=page_no, x=cx, y=cy, w=w, h=h, ox=ox, oy=oy, type=t, dir=d))
                img+=1; cx+=w; rowh=max(rowh,h)
    flush()
    return entries, pages

def write_assets(pet, entries, pages):
    # 页
    os.makedirs(f'{A}/pages/rgba',exist_ok=True)
    for no,im in pages.items():
        im.save(f'{A}/pages/rgba/{no:05d}.webp','WEBP',lossless=True)
    # images/306.json
    d=json.load(open(f'{A}/images/306.json'))
    base=d['base']; img=d['img']
    n0=entries[0]['id']; n1=entries[-1]['id']
    for e in entries:
        ix=e['id']-base
        assert img[ix] is None, f'图号 {e["id"]} 已占用!'
        img[ix]=[1,e['page'],e['x'],e['y'],e['w'],e['h'],e['ox'],e['oy'],e['w'],e['h']]
    json.dump(d, open(f'{A}/images/306.json','w'))
    # 动画表
    acts=[]
    for t,(aname,_) in TYPES.items():
        for dd in range(8):
            fs=[e for e in entries if e['type']==t and e['dir']==dd]
            fs.sort(key=lambda e:e['id'])
            frames=[[e['id'],0,0,0] for e in fs]
            act={'dir':dd,'type':t,'ticks':TICKS[t],'frames':frames,'blend':True}
            if t in (2,1,10):  # 死亡/受击/防御播放完定格
                act['freeze']=1
            acts.append(act)
    anim={'id':pet['PET_ID'],'pages':[f'rgba/{p:05d}' for p in sorted(pages)],'actions':acts}
    json.dump(anim, open(f'{A}/anim/{pet["PET_ID"]}.json','w'))
    print(f'{pet["PET_ID"]}（{pet["SET"]}）: 图号 {n0}~{n1} 共 {len(entries)} 帧, 页 {pet["PAGE_START"]}~{max(pages)} {len(pages)} 个, '
          f'{len(acts)} 动作, 帧引用 {sum(len(a["frames"]) for a in acts)}')

for pet in PETS:
    entries, pages = pack_frames(pet)
    write_assets(pet, entries, pages)
