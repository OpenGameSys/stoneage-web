package data

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// TileAttr 是 mapset.txt 中一个地图图号的属性。
type TileAttr struct {
	XSize      int  // 占地宽（从锚点往 +x 展开 XSize 格，最小 1）
	YSize      int  // 占地高（从锚点往 -y 展开 YSize 格，最小 1）
	Walkable   int  // 0 不可走；1 可走；2 物件专用：无论地块如何都可走
	HaveHeight bool // 有高度（飞行时不可越过）
}

// TileSet 按地图图号索引。不在表中的图号：原版 MAP_getImageInt 返回 FALSE，即不可走、无高度。
type TileSet map[int]TileAttr

// LoadMapSet 读取 mapset.txt（MAP_readMapConfFile）：每行空白分隔，第 1 列图号，
// 第 2、3 列 xsiz / ysiz，第 4 列起依次是 MAP_confentries：walkable、haveheight、defence、…
func LoadMapSet(path string) (TileSet, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	set := TileSet{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		col := strings.Fields(line)
		if len(col) < 5 {
			continue
		}
		num, err := strconv.Atoi(col[0])
		if err != nil {
			continue
		}
		xs, _ := strconv.Atoi(col[1])
		ys, _ := strconv.Atoi(col[2])
		walk, _ := strconv.Atoi(col[3])
		height, _ := strconv.Atoi(col[4])
		set[num] = TileAttr{XSize: max(1, xs), YSize: max(1, ys), Walkable: walk, HaveHeight: height != 0}
	}
	return set, sc.Err()
}

// BuildingFootprint 标出楼层上被不可走多格物件（房屋、大树、围栏等，从锚点往 +x 展开 XSize 格、往 -y 展开 YSize 格）
// 占地覆盖的格子；被覆盖格本身若有 Walkable==2 的强制通行物件（如桥面）则不视为建筑阻挡。
func (s TileSet) BuildingFootprint(f *Floor) []bool {
	if f == nil || f.W <= 0 || f.H <= 0 {
		return nil
	}
	blocked := make([]bool, f.W*f.H)
	for y := 0; y < f.H; y++ {
		for x := 0; x < f.W; x++ {
			obj := int(f.Objs[y*f.W+x])
			if obj <= 99 { // 声音 / 事件记号格，非实体建筑物件
				continue
			}
			attr := s[obj]
			if attr.Walkable != 0 || (attr.XSize <= 1 && attr.YSize <= 1) {
				continue
			}
			for dy := 0; dy < attr.YSize; dy++ {
				ty := y - dy
				if ty < 0 {
					break
				}
				for dx := 0; dx < attr.XSize; dx++ {
					tx := x + dx
					if tx >= f.W {
						break
					}
					idx := ty*f.W + tx
					if s[int(f.Objs[idx])].Walkable != 2 {
						blocked[idx] = true
					}
				}
			}
		}
	}
	return blocked
}

// Walkable 是 map_deal.c MAP_walkAbleFromPoint（非飞行）的语义：
// 物件 walkable=0 不可走；=1 时看地块是否为 1；=2 一定可走；其他值不可走。
func (s TileSet) Walkable(f *Floor, x, y int) bool {
	if !f.In(x, y) {
		return false
	}
	i := y*f.W + x
	if f.Tiles[i] == 0 && f.Objs[i] == 0 {
		// 没画任何东西的格子（地图里的黑色区域）：mapset.txt 把图号 0 列成可走，原版服务端也就放行，玩家能走进室内地图的黑色部分；
		// 这里当作不可走（H5 的差异）。地块是 0 但有物件的（桥、边缘的装饰）照 mapset 的物件规则
		return false
	}
	switch s[int(f.Objs[i])].Walkable {
	case 1:
		return s[int(f.Tiles[i])].Walkable == 1
	case 2:
		return true
	default:
		return false
	}
}
