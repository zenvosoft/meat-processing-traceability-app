package domain

import "fmt"

// code128 lists the bar and space widths of the 107 characters of Code 128.
var code128 = [107]string{
	"212222", "222122", "222221", "121223", "121322", "131222", "122213", "122312", "132212", "221213",
	"221312", "231212", "112232", "122132", "122231", "113222", "123122", "123221", "223211", "221132",
	"221231", "213212", "223112", "312131", "311222", "321122", "321221", "312212", "322112", "322211",
	"212123", "212321", "232121", "111323", "131123", "131321", "112313", "132113", "132311", "211313",
	"231113", "231311", "112133", "112331", "132131", "113123", "113321", "133121", "313121", "211331",
	"231131", "213113", "213311", "213131", "311123", "311321", "331121", "312113", "312311", "332111",
	"314111", "221411", "431111", "111224", "111422", "121124", "121421", "141122", "141221", "112214",
	"112412", "122114", "122411", "142112", "142211", "241211", "221114", "413111", "241112", "134111",
	"111242", "121142", "121241", "114212", "124112", "124211", "411212", "421112", "421211", "212141",
	"214121", "412121", "111143", "111341", "131141", "114113", "114311", "411113", "411311", "113141",
	"114131", "311141", "411131", "211412", "211214", "211232", "2331112",
}

const (
	startB = 104
	stop   = 106
)

// Bar is one dark bar, in modules from the left edge.
type Bar struct{ X, W int }

// Barcode is a drawn code. Width includes the quiet zones of ten modules.
type Barcode struct {
	Text  string
	Width int
	Bars  []Bar
}

// Code128 draws printable ASCII text as Code 128, character set B:
// start, characters, check digit = (104 + sum of position x value) mod 103, stop.
func Code128(text string) (Barcode, error) {
	b := Barcode{Text: text, Width: 10}
	values, sum := []int{startB}, startB
	for i, r := range []byte(text) {
		if r < 32 || r > 126 {
			return b, fmt.Errorf("character %q is not possible in a barcode", r)
		}
		values = append(values, int(r)-32)
		sum += (i + 1) * (int(r) - 32)
	}
	for _, v := range append(values, sum%103, stop) {
		for i, w := range code128[v] {
			n := int(w - '0')
			if i%2 == 0 {
				b.Bars = append(b.Bars, Bar{b.Width, n})
			}
			b.Width += n
		}
	}
	b.Width += 10
	return b, nil
}
