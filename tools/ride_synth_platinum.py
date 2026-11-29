# 合成"人骑白金飞"骑乘动画（原版没有骑白金飞的合绘，需要分层合成）：
#   底层 = 白金飞宠物动画 104452 对应 (dir,type) 的帧（没有的动作用站立帧补）
#   上层 = 12 类人物各自的原版动画（100000+20*(id-1) 系列）同 (dir,type) 的帧
#   人物脚底放在鸟背的背部点（按方向给偏移）
# 输出 104480 + (id-1)；chunk 304/305，页 380 起（避开白朵拉比斯占用的 302/303、页 320-379）。
import json, struct, gzip, os
from PIL import Image
import numpy as np
A='/mnt/data/stoneage-web/repo/assets'
buf = gzip.open(A+'/index.bin.gz','rb').read()
o=8; chunks=struct.unpack_from('<I',buf,o)[0]; o+=4; ch={}
for i in range(chunks):
    c,n = struct.unpack_from('<II',buf,o); ch[c]=[o+8,n]; o+=8+n*16
def entry(id):
    c=id>>12; i=id&0xFFF
    if c not in ch: return None
    base,n=ch[c]
    if i>=n: return None
    p=base+i*16
    if buf[p]==255: return None
    page,x,y,w,h,ox,oy = struct.unpack_from('<7h', buf, p+2)
    return dict(set=buf[p],page=page,x=x,y=y,w=w,h=h,ox=ox,oy=oy)
pal_im = Image.open(A+'/palettes.png').convert('RGB')
pal=np.array([pal_im.getpixel((i,0)) for i in range(256)], dtype=np.uint8)
lut=np.zeros((256,4),dtype=np.uint8); lut[:,:3]=pal; lut[:,3]=255; lut[0]=(0,0,0,0)
pgcache={}
def tile_of(e):
    key=(e['set'], e['page'])
    if key not in pgcache: pgcache[key]=Image.open(A+"/pages/%s/%05d.webp"%('i8' if e['set']==0 else 'rgba', e['page'])).convert('RGB' if e['set']==0 else 'RGBA')
    return pgcache[key].crop((e['x'],e['y'],e['x']+e['w'],e['y']+e['h']))
def frame_img(fid):
    e = entry(fid)
    if e is None: return None, None
    t = tile_of(e)
    if e['set']==0:
        arr = np.array(t)[:,:,0]
        t = Image.fromarray(lut[arr])
    return t, e

d_pet = json.load(open(A+'/anim/104452.json'))
pet_by_key = {}
pet_stand = {}
for a in d_pet['actions']:
    pet_by_key.setdefault((a['dir'], a['type']), a)
    if a['type'] == 0:
        pet_stand.setdefault(a['dir'], a)

# 人物脚底落在鸟帧内的背部点 (x, y)（鸟 tile 坐标）：dir2/6 侧面 43,55 目测验证过；
# dir4 背面鸟背 y≈68（原 55 人物浮在鸟头顶）；dir1/7 斜背面 y≈62；dir3/5 斜正面 y≈50；dir0 正面保持 52。
BACK = {0:(46,52), 1:(52,68), 2:(43,55), 3:(30,60), 4:(46,68), 5:(30,60), 6:(49,55), 7:(52,68)}
# 每类人物同方向 type 0 站立帧 0 号作为基准（各类人物 tile 尺寸不同，逐类取）
CW, CH = 160, 160
def compose(a1):
    """a1 = 人物动作。返回 [(img, anchor_ax, anchor_ay)]，锚点 = 画布中心（≈鸟锚点）。"""
    a2 = pet_by_key.get((a1['dir'], a1['type'])) or pet_stand.get(a1['dir'])
    out=[]
    bx, by = BACK.get(a1['dir'], (46,55))
    # 本方向站立基准帧的 entry（调用方设 stand：dir → 帧号），脚底中心对齐背部点
    _, es = frame_img(stand[a1['dir']] if a1['dir'] in stand else stand[2])
    sw, sh = es['w'], es['h']
    for i, fr in enumerate(a1['frames']):
        t1, e1 = frame_img(fr[0])
        if t1 is None: continue
        C = Image.new('RGBA', (CW, CH), (0,0,0,0))
        px = py = None
        # 鸟（底层）：锚点 = 画布中心
        if a2 is not None:
            t3, e3 = frame_img(a2['frames'][i % len(a2['frames'])][0])
            if t3 is not None:
                C.alpha_composite(t3, (CW//2+e3['ox'], CH//2+e3['oy']))
        # 人物（上层）：站立基准按脚底中心贴背部点（鸟 tile 原点 + 背部点），其余帧加
        # 与站立基准的 ox/oy 差（保留人物动画自身位移）；鸟帧随帧摆动，人跟着鸟 tile 原点走。
        if a2 is not None and t3 is not None:
            px = CW//2 + e3['ox'] + bx - sw//2 + (e1['ox'] - es['ox'])
            py = CH//2 + e3['oy'] + by - sh    + (e1['oy'] - es['oy'])
        else:
            px, py = CW//2 + e1['ox'], CH//2 + e1['oy']
        C.alpha_composite(t1, (px, py))
        bbox = C.getbbox()
        if bbox is None: continue
        im2 = C.crop(bbox)
        anchor = (CW//2 - bbox[0], CH//2 - bbox[1])
        out.append((im2, anchor[0], anchor[1]))
    return out

# 12 类人物
bases = [100000+20*i for i in range(12)]
outs = [104480+i for i in range(12)]
frames_flat = []   # (img, ax, ay)
actions_per = []
for out_no, hb in zip(outs, bases):
    d1 = json.load(open(A+'/anim/%d.json' % hb))
    # 本类人物各方向的站立基准帧（tile 尺寸/锚点），用于对齐背部点
    stand = {}
    for a in d1['actions']:
        if a['type'] == 0:
            stand.setdefault(a['dir'], a['frames'][0][0])
    meta = []
    for a1 in d1['actions']:
        imgs = compose(a1)
        fr = []
        for im, ax, ay in imgs:
            fr.append(len(frames_flat))
            frames_flat.append((im, ax, ay))
        meta.append({'dir':a1['dir'],'type':a1['type'],'ticks':a1['ticks'],'freeze':a1.get('freeze',0),'frames':fr})
    actions_per.append((out_no, meta))
    print(out_no, '← 人物', hb, '动作', len(meta))
print('总帧数', len(frames_flat))

PAGE_W=1024
pages_out={}
page_no=380
entries=[]
cur=Image.new('RGBA',(PAGE_W,1024),(0,0,0,0))
cx=cy=rowh=0
CHUNK=304
def flush():
    global cur,cx,cy,rowh,page_no
    if cx>0 or cy>0:
        h=cy+rowh
        pages_out[page_no]=cur.crop((0,0,PAGE_W,h))
    cur=Image.new('RGBA',(PAGE_W,1024),(0,0,0,0))
    cx=cy=0; rowh=0
    page_no+=1
for im,ax,ay in frames_flat:
    w,h=im.size
    if cx+w>PAGE_W:
        cy+=rowh; cx=0; rowh=0
    if cy+h>1024:
        flush()
    cur.alpha_composite(im,(cx,cy))
    entries.append((len(entries), page_no, cx, cy, w, h, -ax, -ay))
    cx+=w; rowh=max(rowh,h)
flush()
os.makedirs(A+'/pages/rgba',exist_ok=True)
# 清旧自建页（380-439）防残留
for f in os.listdir(A+'/pages/rgba'):
    no = int(f[:5])
    if 380 <= no < 440:
        os.remove(A+'/pages/rgba/'+f)
for no,im in pages_out.items():
    im.save(A+'/pages/rgba/%05d.webp'%no, 'WEBP', lossless=True)
print('页数', len(pages_out), min(pages_out), '-', max(pages_out))
chunks_out={}
for (gid,page,x,y,w,h,ox,oy) in entries:
    c, ix = CHUNK + (gid>>12), gid & 0xFFF
    lst = chunks_out.setdefault(c, [0]*4096)
    lst[ix]=[1,page,x,y,w,h,ox,oy]
for c, lst in sorted(chunks_out.items()):
    json.dump({'base':c<<12,'img':lst}, open(A+'/images/%d.json'%c,'w'))
    print('images/%d.json 写好' % c)
for out_no, meta in actions_per:
    anim={'id':out_no,'pages':['rgba/%05d'%p for p in sorted(pages_out)],
          'actions':[{'dir':m['dir'],'type':m['type'],'ticks':m['ticks'],'freeze':m['freeze'],
                      'frames':[[((CHUNK+(i>>12))<<12)+(i&0xFFF),0,0,0] for i in m['frames']]} for m in meta]}
    json.dump(anim, open(A+'/anim/%d.json'%out_no,'w'))
print('动画写好:', [a[0] for a in actions_per])
