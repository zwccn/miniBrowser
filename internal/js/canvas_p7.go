// P7-B B9：Canvas 2D 的矩阵辅助、像素读写与 DataURL 导出。
package js

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"strconv"
	"strings"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"gobrowser/internal/canvas"
)

func matrixObject(r *moejs.Realm, m [6]float64) moejs.Value {
	obj := r.NewObject()
	for i, k := range []string{"a", "b", "c", "d", "e", "f"} {
		_ = obj.DefinePropertyOrThrow(r, r.KeyFromGoString(k), engine.DataDescriptor(engine.NumberValue(m[i]), 0))
	}
	return engine.ObjectValue(obj)
}

func (e *MoeEngine) matrixFromObject(o *engine.Object) [6]float64 {
	r := e.rt.Realm()
	m := [6]float64{1, 0, 0, 1, 0, 0}
	for i, k := range []string{"a", "b", "c", "d", "e", "f"} {
		if v, err := o.Get(r, r.KeyFromGoString(k), engine.ObjectValue(o)); err == nil && v.IsNumber() {
			m[i] = v.AsNumber()
		}
	}
	return m
}

// canvasRoundRadius 从 roundRect 的第 5 个参数解析圆角半径（数字或 1~4 元素数组）。
// 当前光栅化使用统一圆角半径，取各角最小值以贴合最常见用法。
func (e *MoeEngine) canvasRoundRadius(a []moejs.Value, idx int) float64 {
	if len(a) <= idx {
		return 0
	}
	v := a[idx]
	if v.IsNumber() {
		return math.Max(0, v.AsNumber())
	}
	if !v.IsObject() {
		return 0
	}
	o := v.AsObject()
	r := e.rt.Realm()
	n, err := o.Get(r, r.KeyFromGoString("length"), engine.ObjectValue(o))
	if err != nil || !n.IsNumber() || n.AsNumber() <= 0 {
		return 0
	}
	minR := math.Inf(1)
	limit := int(n.AsNumber())
	if limit > 4 {
		limit = 4
	}
	for i := 0; i < limit; i++ {
		elem, err := o.Get(r, r.KeyFromGoString(strconv.Itoa(i)), engine.ObjectValue(o))
		if err == nil && elem.IsNumber() {
			val := elem.AsNumber()
			if val < minR {
				minR = val
			}
		}
	}
	if math.IsInf(minR, 1) {
		return 0
	}
	return math.Max(0, minR)
}

func estimateTextWidth(s string, fontSize float64) float64 {
	if fontSize <= 0 {
		fontSize = 10
	}
	w := 0.0
	for _, r := range s {
		switch {
		case r == ' ':
			w += 0.30
		case r >= 0x2E80: // CJK 与全角字符
			w += 1.0
		case strings.ContainsRune("ilI.,:;'|!()[]", r):
			w += 0.30
		case strings.ContainsRune("WMmw@#%", r):
			w += 0.85
		default:
			w += 0.55
		}
	}
	return w * fontSize
}

// installCanvasPixels 挂载 getImageData / putImageData / toDataURL。
// 注意：moejs 不提供 TypedArray，因此 ImageData.data 以普通 JS Array 承载 RGBA 字节。
func (e *MoeEngine) installCanvasPixels(obj *engine.Object, st *canvasStyle) {
	e.defineMethod(obj, "getImageData", 4, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		sx, sy, sw, sh := numFromArgs(a, 0), numFromArgs(a, 1), numFromArgs(a, 2), numFromArgs(a, 3)
		w, h := int(math.Floor(sw)), int(math.Floor(sh))
		if w < 1 || h < 1 || e.CanvasRasterizer == nil {
			return e.newImageData(w, h, nil), nil
		}
		const maxPixels = 4096 * 4096
		if w*h > maxPixels {
			w, h = 0, 0
		}
		src := e.CanvasRasterizer(st.surface)
		rgba := image.NewRGBA(image.Rect(0, 0, w, h))
		if src != nil {
			b := src.Bounds()
			x0, y0 := int(math.Floor(sx)), int(math.Floor(sy))
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					px, py := x0+x, y0+y
					if px >= b.Min.X && px < b.Max.X && py >= b.Min.Y && py < b.Max.Y {
						rgba.SetRGBA(x, y, color.RGBAModel.Convert(src.At(px, py)).(color.RGBA))
					}
				}
			}
		}
		return e.newImageData(w, h, rgba), nil
	})
	e.defineMethod(obj, "putImageData", 3, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if len(a) < 1 || !a[0].IsObject() {
			return moejs.Undefined(), nil
		}
		imgData := a[0].AsObject()
		r := e.rt.Realm()
		wv, _ := imgData.Get(r, r.KeyFromGoString("width"), engine.ObjectValue(imgData))
		hv, _ := imgData.Get(r, r.KeyFromGoString("height"), engine.ObjectValue(imgData))
		dv, _ := imgData.Get(r, r.KeyFromGoString("data"), engine.ObjectValue(imgData))
		w, h := int(wv.AsNumber()), int(hv.AsNumber())
		if w < 1 || h < 1 || !dv.IsObject() {
			return moejs.Undefined(), nil
		}
		const maxPixels = 4096 * 4096
		if w*h > maxPixels {
			return moejs.Undefined(), nil
		}
		dataObj := dv.AsObject()
		dr := e.rt.Realm()
		lenVal, _ := dataObj.Get(dr, dr.KeyFromGoString("length"), engine.ObjectValue(dataObj))
		n := int(lenVal.AsNumber())
		if n < w*h*4 {
			n = w * h * 4
		}
		rgba := image.NewRGBA(image.Rect(0, 0, w, h))
		pix := rgba.Pix
		for i := 0; i < n && i < len(pix); i++ {
			v, err := dataObj.Get(dr, dr.KeyFromGoString(strconv.Itoa(i)), engine.ObjectValue(dataObj))
			if err == nil && v.IsNumber() {
				pix[i] = byte(clampByte(v.AsNumber()))
			}
		}
		// putImageData 不受 CTM 影响，命令直接写入设备像素。
		st.surface.Append(canvas.Command{
			Op: canvas.OpPutImageData, Image: rgba,
			X: numFromArgs(a, 1), Y: numFromArgs(a, 2),
		})
		e.doc.MarkDirty()
		return moejs.Undefined(), nil
	})
	e.defineMethod(obj, "toDataURL", 1, func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		if e.CanvasRasterizer == nil {
			return moejs.String("data:,"), nil
		}
		img := e.CanvasRasterizer(st.surface)
		if img == nil {
			return moejs.String("data:,"), nil
		}
		mime := "image/png"
		if len(a) > 0 && strings.HasPrefix(strings.ToLower(a[0].String()), "image/jpeg") {
			mime = "image/jpeg"
		}
		var buf bytes.Buffer
		var err error
		if mime == "image/jpeg" {
			err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92})
		} else {
			mime = "image/png"
			err = png.Encode(&buf, img)
		}
		if err != nil {
			return moejs.String("data:,"), nil
		}
		return moejs.String("data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(buf.Bytes())), nil
	})
}

func (e *MoeEngine) newImageData(w, h int, rgba *image.RGBA) moejs.Value {
	r := e.rt.Realm()
	vals := make([]moejs.Value, 0, w*h*4)
	if rgba != nil {
		for _, b := range rgba.Pix {
			vals = append(vals, engine.NumberValue(float64(b)))
		}
	} else {
		for i := 0; i < w*h*4; i++ {
			vals = append(vals, engine.NumberValue(0))
		}
	}
	obj := r.NewObject()
	e.defineValue(obj, "width", engine.NumberValue(float64(w)))
	e.defineValue(obj, "height", engine.NumberValue(float64(h)))
	e.defineValue(obj, "data", engine.ObjectValue(r.NewArrayFromSlice(vals)))
	return engine.ObjectValue(obj)
}

func numFromArgs(a []moejs.Value, i int) float64 {
	if i < len(a) && a[i].IsNumber() {
		return a[i].AsNumber()
	}
	return 0
}

func clampByte(v float64) int {
	if math.IsNaN(v) || v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return int(v + 0.5)
}
