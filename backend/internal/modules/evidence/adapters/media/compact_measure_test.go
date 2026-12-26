package media

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
)

// The numbers of B-BR-M08 come from this measurement. It draws synthetic
// pictures, takes them through the real chain (a first JPEG at the qualities of
// the app, the sanitized copy, Compact) and lets a program read every digit: it
// compares what is left with the ten digits drawn in the same place and takes the
// most alike. The first JPEG comes from the Go encoder, not from the phone's.
// The result is the smallest height from which the digits are still read, a best
// case that a person does not reach, so compare the rows with the first one.
//
// ANPFUEL_PHOTO_MEASURE=<directory> go test -v -run TestStrongCompression \
//	./internal/modules/evidence/adapters/media
//
// takes about a minute, prints the whole table and leaves samples there to judge
// by eye. Without it the test holds the chosen numbers to their thresholds, on
// the lights in the dark and on the black text.

// point is a place in a digit one unit high and 0.6 wide.
type point struct{ x, y float64 }

func arc(cx, cy, rx, ry, from, to float64) (line []point) {
	for i := range 13 {
		at := (from + (to-from)*float64(i)/12) * math.Pi / 180
		line = append(line, point{cx + rx*math.Cos(at), cy + ry*math.Sin(at)})
	}
	return line
}

// printed holds the strokes of the digits of a painted board or a screen.
var printed = [10][][]point{
	{arc(.3, .5, .23, .41, 0, 360)},
	{{{.12, .28}, {.34, .09}, {.34, .91}}},
	{append(arc(.3, .32, .23, .23, 180, 380), point{.07, .91}, point{.54, .91})},
	{arc(.28, .3, .22, .21, -150, 90), arc(.28, .7, .24, .21, -90, 150)},
	{{{.42, .91}, {.42, .09}, {.05, .67}, {.56, .67}}},
	{append([]point{{.5, .09}, {.13, .09}, {.1, .47}}, arc(.29, .65, .24, .26, -135, 140)...)},
	{arc(.3, .67, .23, .24, 0, 360), {{.46, .09}, {.22, .3}, {.07, .62}}},
	{{{.06, .09}, {.54, .09}, {.24, .91}}},
	{arc(.3, .29, .19, .2, 0, 360), arc(.3, .7, .23, .21, 0, 360)},
	{arc(.3, .33, .23, .24, 0, 360), {{.14, .91}, {.38, .7}, {.53, .38}}},
}

// segments holds the strokes of a digit made of seven lights.
var segments = func() (digits [10][][]point) {
	bars := [7][]point{
		{{.15, .08}, {.45, .08}}, {{.52, .15}, {.52, .43}}, {{.52, .57}, {.52, .85}}, {{.15, .92}, {.45, .92}},
		{{.08, .57}, {.08, .85}}, {{.08, .15}, {.08, .43}}, {{.15, .5}, {.45, .5}},
	}
	for digit, lit := range []string{"abcdef", "bc", "abged", "abgcd", "fgbc", "afgcd", "afgedc", "abc", "abcdefg", "abcdfg"} {
		for _, bar := range lit {
			digits[digit] = append(digits[digit], bars[bar-'a'])
		}
	}
	return digits
}()

// inks tells how much of a pixel the strokes of each digit cover. (x, y) is the
// place of the pixel in units of a digit that is height pixels high, and soft is
// the width of an edge in pixels.
func (s style) inks(x, y, height, soft float64) (covered [10]float64) {
	for digit, strokes := range s.strokes {
		nearest := math.Inf(1)
		for _, line := range strokes {
			for i := 1; i < len(line); i++ {
				a, b := line[i-1], line[i]
				dx, dy := b.x-a.x, b.y-a.y
				along := max(0, min(1, ((x-a.x)*dx+(y-a.y)*dy)/(dx*dx+dy*dy)))
				u, v := x-a.x-along*dx, y-a.y-along*dy
				nearest = min(nearest, u*u+v*v)
			}
		}
		covered[digit] = max(0, min(1, .5-(math.Sqrt(nearest)-s.stroke/2)*height/soft))
	}
	return covered
}

type style struct {
	strokes    [10][][]point
	stroke     float64
	text, back [3]float64
}

// camera is what stands between the digits and their picture.
type camera struct {
	turn, narrow, lean float64 // rotation, foreshortening and perspective
	soft               float64 // width of an edge in pixels
	move               point   // way of the hand while the shutter is open
	grain, dark        float64 // noise, and light lost from one side to the other
}

type digitCell struct {
	height, digit int
	pixels        []int
	models        [][10]float64 // the ink of the ten digits at each pixel
}

type sheet struct {
	img   *image.RGBA
	style style
	cells []*digitCell
}

// draw writes one row of random digits for each height on a board, as the camera
// sees it. around paints what is outside the board.
func draw(random *rand.Rand, size image.Point, board image.Rectangle, heights []int, look style, seen camera, around func(x, y int) [3]float64) sheet {
	const pitch, leading, perRow = .85, 1.7, 36
	type row struct {
		top, height float64
		cells       []*digitCell
	}
	out := sheet{img: image.NewRGBA(image.Rectangle{Max: size}), style: look}
	var rows []row
	top, left := float64(board.Min.Y)+10, float64(board.Min.X)+10
	for _, h := range heights {
		r := row{top: top, height: float64(h)}
		for range min(perRow, int(float64(board.Dx()-20)/pitch/float64(h))) {
			r.cells = append(r.cells, &digitCell{height: h, digit: random.IntN(10)})
		}
		out.cells = append(out.cells, r.cells...)
		rows, top = append(rows, r), top+leading*float64(h)
	}
	sin, cos := math.Sincos(seen.turn)
	middle := point{float64(size.X) / 2, float64(size.Y) / 2}
	onBoard := func(x, y float64) point {
		x, y = x-middle.x, y-middle.y
		w := 1 + seen.lean*x/float64(size.X)
		return point{middle.x + (x*cos+y*sin)/w/seen.narrow, middle.y + (y*cos-x*sin)/w}
	}
	steps := []float64{0}
	if seen.move != (point{}) {
		steps = []float64{-.5, -.25, 0, .25, .5}
	}
	for y := range size.Y {
		for x := range size.X {
			p := onBoard(float64(x), float64(y))
			level := around(x, y)
			if image.Pt(int(p.x), int(p.y)).In(board) {
				level = look.back
			}
			for _, r := range rows {
				v, u := (p.y-r.top)/r.height, (p.x-left)/r.height/pitch
				if v < -.3 || v >= 1.3 || u < 0 || int(u) >= len(r.cells) {
					continue
				}
				cell := r.cells[int(u)]
				var model [10]float64
				for _, step := range steps {
					q := onBoard(float64(x)+step*seen.move.x, float64(y)+step*seen.move.y)
					for digit, ink := range look.inks((q.x-left)/r.height-math.Floor(u)*pitch-.12, (q.y-r.top)/r.height, r.height, seen.soft) {
						model[digit] += ink / float64(len(steps))
					}
				}
				cell.pixels, cell.models = append(cell.pixels, y*size.X+x), append(cell.models, model)
				for i := range level {
					level[i] = look.back[i] + model[cell.digit]*(look.text[i]-look.back[i])
				}
			}
			light, noise := 1-seen.dark*float64(x)/float64(size.X), seen.grain*random.NormFloat64()
			at := func(i int) uint8 { return clamp(int(math.Round(level[i]*light + noise))) }
			out.img.SetRGBA(x, y, color.RGBA{R: at(0), G: at(1), B: at(2), A: 0xff})
		}
	}
	return out
}

// read tells for every height how many digits a picture of the sheet has lost.
// The picture may be smaller than the sheet.
func (s sheet) read(encoded []byte) (count, lost map[int]int, err error) {
	img, err := decode(encoded)
	if err != nil {
		return nil, nil, err
	}
	pixels, size, full := img.(image.RGBA64Image), img.Bounds().Size(), s.img.Bounds().Size()
	at := func(x, y int) (along float64) {
		c := pixels.RGBA64At(max(0, min(size.X-1, x)), max(0, min(size.Y-1, y)))
		for i, level := range [3]uint16{c.R, c.G, c.B} {
			along += float64(level>>8) * (s.style.text[i] - s.style.back[i])
		}
		return along
	}
	count, lost = map[int]int{}, map[int]int{}
	for _, cell := range s.cells {
		values := make([]float64, len(cell.pixels))
		for i, pixel := range cell.pixels {
			x := (float64(pixel%full.X)+.5)*float64(size.X)/float64(full.X) - .5
			y := (float64(pixel/full.X)+.5)*float64(size.Y)/float64(full.Y) - .5
			left, top := int(math.Floor(x)), int(math.Floor(y))
			a, b := x-float64(left), y-float64(top)
			if a == 0 && b == 0 {
				values[i] = at(left, top)
				continue
			}
			values[i] = (at(left, top)*(1-a)+at(left+1, top)*a)*(1-b) + (at(left, top+1)*(1-a)+at(left+1, top+1)*a)*b
		}
		best, alike := 0, math.Inf(-1)
		for digit := range 10 {
			if c := correlation(values, cell.models, digit); c > alike {
				best, alike = digit, c
			}
		}
		count[cell.height]++
		if best != cell.digit {
			lost[cell.height]++
		}
	}
	return count, lost, nil
}

func correlation(values []float64, models [][10]float64, digit int) float64 {
	var sa, sb, saa, sbb, sab float64
	for i, a := range values {
		b := models[i][digit]
		sa, sb, saa, sbb, sab = sa+a, sb+b, saa+a*a, sbb+b*b, sab+a*b
	}
	n := float64(len(values))
	return (sab - sa*sb/n) / math.Sqrt((saa-sa*sa/n)*(sbb-sb*sb/n)+1e-9)
}

// The boards of a station: lights in the dark, dark paint on yellow, and white
// paint on blue in poor light.
var (
	boardStyles = []style{
		{segments, .13, [3]float64{235, 60, 45}, [3]float64{22, 20, 24}},
		{printed, .15, [3]float64{38, 34, 30}, [3]float64{232, 196, 44}},
		{printed, .13, [3]float64{188, 190, 192}, [3]float64{44, 62, 104}},
	}
	boardCameras = []camera{
		{turn: .05, narrow: .95, lean: .12, soft: 1.8, move: point{1.5, .8}, grain: 6},
		{turn: -.03, narrow: .92, lean: -.15, soft: 1.5, grain: 3, dark: .35},
		{turn: .02, narrow: 1, lean: .05, soft: 2, move: point{-.6, 2}, grain: 5, dark: .2},
	}
	// Black and grey text on a white page, and white text on a coloured button.
	screenStyles = []style{
		{printed, .12, [3]float64{30, 30, 30}, [3]float64{255, 255, 255}},
		{printed, .11, [3]float64{117, 117, 117}, [3]float64{255, 255, 255}},
		{printed, .12, [3]float64{255, 255, 255}, [3]float64{25, 90, 190}},
	}
)

// clouds answers a soft random pattern between 0 and 1.
func clouds(random *rand.Rand) func(x, y float64) float64 {
	var tones [64][64]float64
	for y := range tones {
		for x := range tones[y] {
			tones[y][x] = random.Float64()
		}
	}
	return func(x, y float64) float64 {
		l, r := int(math.Floor(x)), int(math.Floor(y))
		a, b := x-float64(l), y-float64(r)
		at := func(x, y int) float64 { return tones[y&63][x&63] }
		return (at(l, r)*(1-a)+at(l+1, r)*a)*(1-b) + (at(l, r+1)*(1-a)+at(l+1, r+1)*a)*b
	}
}

// board draws what a phone sees of one price board, with trees and sky around it.
func board(which int, seed uint64, heights []int) sheet {
	random := rand.New(rand.NewPCG(seed, uint64(which)))
	soft := clouds(random)
	return draw(random, image.Pt(1600, 1200), image.Rect(230, 260, 1370, 960), heights, boardStyles[which], boardCameras[which], func(x, y int) [3]float64 {
		u, v := float64(x), float64(y)
		if v < 420+60*soft(u/70, 3) {
			return [3]float64{150 + v/12, 175 + v/14, 215}
		}
		leaves := 60 + 70*soft(u/90, v/90) + 50*soft(u/17, v/17) + 40*soft(u/5, v/5)
		return [3]float64{leaves * .8, leaves, leaves * .55}
	})
}

// screen draws a help report picture: a phone screen, exact to the pixel.
func screen(which int, seed uint64, heights []int) sheet {
	return draw(rand.New(rand.NewPCG(seed, uint64(which))), image.Pt(1080, 2400), image.Rect(20, 300, 1060, 2300), heights, screenStyles[which], camera{narrow: 1, soft: 1}, func(_, y int) [3]float64 {
		if y < 160 {
			return [3]float64{12, 12, 14}
		}
		return [3]float64{240, 242, 245}
	})
}

// portrait draws a face with soft light, hair and cloth before a blurred
// background, at the size the phones send.
func portrait(seed uint64) *image.RGBA {
	random := rand.New(rand.NewPCG(seed, 3))
	soft := clouds(random)
	skins := [][3]float64{{224, 178, 150}, {150, 102, 74}, {92, 60, 44}}
	skin, hair := skins[seed%3], [3]float64{38, 28, 24}
	img := image.NewRGBA(image.Rect(0, 0, 512, 512))
	for y := range 512 {
		for x := range 512 {
			u, v := float64(x), float64(y)
			glow := soft(u/110, v/110)
			level := [3]float64{70 + 90*glow, 100 + 80*glow, 120 + 60*glow}
			// over paints an ellipse with a soft edge.
			over := func(cx, cy, rx, ry, edge float64, colour [3]float64) {
				d := (math.Hypot((u-cx)/rx, (v-cy)/ry) - 1) * min(rx, ry)
				share := max(0, min(1, .5-d/edge))
				for i := range level {
					level[i] += share * (colour[i] - level[i])
				}
			}
			lit := func(base [3]float64, by float64) [3]float64 {
				return [3]float64{base[0] * by, base[1] * by, base[2] * by}
			}
			light := 1.08 - .5*math.Pow(math.Abs(u-225)/190, 2) - .25*math.Pow(math.Abs(v-230)/220, 2) + .05*soft(u/9, v/9)
			cloth := .8 + .25*soft(u/40, v/60) + .12*float64((x+y)/4%2)
			strands := .7 + 1.1*soft(u/2.2, v/40)
			over(256, 560, 250, 170, 3, lit([3]float64{60, 84, 130}, cloth))
			over(256, 390, 62, 90, 4, lit(skin, light*.78))
			over(256, 205, 150, 165, 5, lit(hair, strands))
			over(256, 245, 118, 152, 4, lit(skin, light))
			for _, side := range []float64{-1, 1} {
				eye := 256 + side*46
				over(eye, 206, 26, 5, 3, lit(hair, strands))
				over(eye, 232, 20, 10, 2, [3]float64{236, 232, 228})
				over(eye+3, 232, 9, 9, 2, [3]float64{70, 46, 30})
				over(eye+3, 232, 4, 4, 1.5, [3]float64{8, 8, 8})
				over(eye+6, 229, 2, 2, 1, [3]float64{250, 250, 250})
				over(256+side*10, 290, 5, 3, 3, lit(skin, .5))
			}
			over(256, 334, 34, 9, 3, lit([3]float64{178, 92, 88}, light))
			over(256, 332, 31, 2, 2, lit([3]float64{110, 48, 46}, light))
			noise := 2 * random.NormFloat64()
			at := func(i int) uint8 { return clamp(int(math.Round(level[i] + noise))) }
			img.SetRGBA(x, y, color.RGBA{R: at(0), G: at(1), B: at(2), A: 0xff})
		}
	}
	return img
}

// similarity is the measure that the app holds a new driver photo to, at least
// 0.90: the mean SSIM of 8x8 blocks (public-drivers.md).
func similarity(t *testing.T, source *image.RGBA, encoded []byte) float64 {
	t.Helper()
	img, err := decode(encoded)
	if err != nil {
		t.Fatal(err)
	}
	bounds, sum, blocks := source.Bounds(), 0.0, 0
	for y := 0; y < bounds.Dy(); y += 8 {
		for x := 0; x < bounds.Dx(); x += 8 {
			var a, b, aa, bb, ab [3]float64
			for i := range 64 {
				p := source.RGBAAt(x+i%8, y+i/8)
				q := color.RGBAModel.Convert(img.At(x+i%8, y+i/8)).(color.RGBA)
				for c, pair := range [3][2]uint8{{p.R, q.R}, {p.G, q.G}, {p.B, q.B}} {
					u, v := float64(pair[0])/64, float64(pair[1])/64
					a[c], b[c], aa[c], bb[c], ab[c] = a[c]+u, b[c]+v, aa[c]+64*u*u, bb[c]+64*v*v, ab[c]+64*u*v
				}
			}
			for c := range 3 {
				sum += (2*a[c]*b[c] + 6.5025) / (a[c]*a[c] + b[c]*b[c] + 6.5025) *
					(2*(ab[c]-a[c]*b[c]) + 58.5225) / (aa[c] + bb[c] - a[c]*a[c] - b[c]*b[c] + 58.5225)
				blocks++
			}
		}
	}
	return sum / float64(blocks)
}

type setting struct{ side, quality int }

// today stands for the sanitized copy as it is stored without strong compression.
var today = setting{}

func (s setting) apply(clean []byte) []byte {
	if s == today {
		return clean
	}
	return Compact(clean, s.side, s.quality)
}

func (s setting) String() string {
	if s == today {
		return "today           "
	}
	return fmt.Sprintf("%4d, quality %2d", s.side, s.quality)
}

// keep leaves a sample for the eye when the whole measurement runs.
func keep(t *testing.T, kind string, which int, s setting, picture []byte) {
	t.Helper()
	if dir := os.Getenv(measureVariable); dir != "" {
		name := fmt.Sprintf("%s-%d-%d-q%d.jpg", kind, which, s.side, s.quality)
		if err := os.WriteFile(filepath.Join(dir, name), picture, 0o600); err != nil {
			t.Error(err)
		}
	}
}

const measureVariable = "ANPFUEL_PHOTO_MEASURE"

type outcome struct {
	before, after int
	// count and lost hold the digits by style and height.
	count, lost map[[2]int]int
}

// readable is the smallest height from which 99 of 100 digits are read in every
// style, there and at every larger height; 0 when there is none.
func (o outcome) readable(heights []int) (from int) {
	for _, h := range slices.Backward(heights) {
		for at := range o.count {
			if at[1] == h && 100*o.lost[at] > o.count[at] {
				return from
			}
		}
		from = h
	}
	return from
}

// digits takes that many sheets, one style after the other, through the chain and
// through the settings.
// phone holds the qualities that the app tries until a picture has limit bytes.
func digits(t *testing.T, kind string, sheetOf func(int, uint64, []int) sheet, sheets int, heights, phone []int, limit int, settings []setting) []outcome {
	t.Helper()
	outcomes := make([]outcome, len(settings))
	for i := range outcomes {
		outcomes[i] = outcome{count: map[[2]int]int{}, lost: map[[2]int]int{}}
	}
	var mu sync.Mutex
	var wait sync.WaitGroup
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	for job := range sheets {
		wait.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			which := job % len(boardStyles)
			s := sheetOf(which, uint64(job), heights)
			var sent []byte
			for _, quality := range phone {
				// What cannot be encoded fails right below.
				if sent, _ = encode(s.img, quality); len(sent) <= limit {
					break
				}
			}
			clean, err := Sanitize(sent)
			if err != nil {
				t.Error(err)
				return
			}
			for i, set := range settings {
				out := set.apply(clean)
				count, lost, err := s.read(out)
				if err != nil {
					t.Error(err)
					return
				}
				if job < len(boardStyles) {
					keep(t, kind, which, set, out)
				}
				mu.Lock()
				outcomes[i].before += len(clean)
				outcomes[i].after += len(out)
				for h := range count {
					outcomes[i].count[[2]int{which, h}] += count[h]
					outcomes[i].lost[[2]int{which, h}] += lost[h]
				}
				mu.Unlock()
			}
		})
	}
	wait.Wait()
	return outcomes
}

func TestStrongCompressionKeepsDigitsReadable(t *testing.T) {
	for _, kind := range []struct {
		name     string
		sheet    func(int, uint64, []int) sheet
		phone    []int
		limit    int
		chosen   setting
		others   []setting
		heights  []int
		readable int // height that must stay readable
		share    int // largest part of the bytes of today, in percent
	}{
		{"price", board, []int{85, 70, 55}, 256 << 10, setting{PricePhotoSide, PricePhotoQuality},
			[]setting{{1600, 30}, {1600, 15}, {1600, 10}, {1280, 20}, {1280, 10}, {1024, 20}}, []int{10, 12, 14, 16, 18, 20, 24, 28, 32}, 16, 30},
		{"help", screen, []int{90, 80, 70}, 3 << 20, setting{HelpPictureSide, HelpPictureQuality},
			[]setting{{2048, 30}, {2048, 15}, {2048, 10}, {2400, 20}, {1600, 20}, {1280, 20}}, []int{8, 10, 12, 14, 16, 18, 20, 24}, 12, 60},
	} {
		t.Run(kind.name, func(t *testing.T) {
			sheets, heights, settings := 1, []int{kind.readable, 24}, []setting{kind.chosen}
			if os.Getenv(measureVariable) != "" {
				sheets, heights, settings = 36, kind.heights, append([]setting{kind.chosen, today}, kind.others...)
			}
			outcomes := digits(t, kind.name, kind.sheet, sheets, heights, kind.phone, kind.limit, settings)
			for i, o := range outcomes {
				t.Logf("%s: %3d KiB of %3d, digits read from %d px", settings[i], o.after/sheets>>10, o.before/sheets>>10, o.readable(heights))
			}
			if from := outcomes[0].readable(heights); from == 0 || from > kind.readable {
				t.Errorf("digits are read from %d px, want %d: %v lost", from, kind.readable, outcomes[0].lost)
			}
			if 100*outcomes[0].after > kind.share*outcomes[0].before {
				t.Errorf("%d bytes from %d", outcomes[0].after, outcomes[0].before)
			}
		})
	}
}

func TestStrongCompressionOfADriverPhoto(t *testing.T) {
	settings := []setting{{DriverPhotoSide, DriverPhotoQuality}}
	if os.Getenv(measureVariable) != "" {
		settings = append(settings, today, setting{512, 40}, setting{512, 30}, setting{512, 15}, setting{512, 10})
	}
	for i, set := range settings {
		var before, after int
		alike := 1.0
		for seed := range uint64(3) {
			img := portrait(seed)
			sent := jpegOf(t, img, 90)
			out := set.apply(sent)
			keep(t, "driver", int(seed), set, out)
			before, after, alike = before+len(sent), after+len(out), min(alike, similarity(t, img, out))
		}
		t.Logf("%s: %5.1f KiB of %.1f, similarity %.3f", set, float64(after)/3/1024, float64(before)/3/1024, alike)
		if i == 0 && (4*after > before || alike < .85) {
			t.Errorf("%d bytes from %d, similarity %.3f", after, before, alike)
		}
	}
}
