package ui

import "sync"

// 256 色模式：把 24 位色查表映射到 xterm-256 调色板，
// 转义序列从 ~38 字节降到 ~21 字节，老终端也更稳。
var (
	lut256     [32768]uint8
	lut256Once sync.Once
)

func colorIndex256(r, g, b byte) uint8 {
	lut256Once.Do(buildLUT256)
	key := int(r)>>3<<10 | int(g)>>3<<5 | int(b)>>3
	return lut256[key]
}

func buildLUT256() {
	var pal [256][3]int32
	levels := [6]int32{0, 95, 135, 175, 215, 255}
	for r := 0; r < 6; r++ {
		for g := 0; g < 6; g++ {
			for b := 0; b < 6; b++ {
				pal[16+36*r+6*g+b] = [3]int32{levels[r], levels[g], levels[b]}
			}
		}
	}
	for i := 0; i < 24; i++ {
		v := int32(8 + i*10)
		pal[232+i] = [3]int32{v, v, v}
	}

	// 只从 16-255 里找最近色，避免终端自定义的 0-15 系统色影响观感
	for key := 0; key < 32768; key++ {
		r := int32((key>>10)&31)*8 + 4
		g := int32((key>>5)&31)*8 + 4
		b := int32(key&31)*8 + 4
		best, bestDist := 16, int32(1<<30)
		for i := 16; i < 256; i++ {
			dr := r - pal[i][0]
			dg := g - pal[i][1]
			db := b - pal[i][2]
			d := dr*dr + dg*dg + db*db
			if d < bestDist {
				bestDist, best = d, i
			}
		}
		lut256[key] = uint8(best)
	}
}
