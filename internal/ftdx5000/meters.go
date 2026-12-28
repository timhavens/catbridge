package ftdx5000

// The scales Hamlib has for this radio, read from the one JTDX comes with (2026-12-28)
// at every 15 of the 0 to 255 the radio gives. They haven't been checked against a wattmeter.
var (
	sScale     = []float64{-54, -47, -41, -34, -27, -20, -14, -8, -3, 3, 10, 17, 24, 32, 37, 43, 50, 60}
	swrScale   = []float64{1, 1.039, 1.233, 1.385, 1.471, 1.708, 2.020, 2.314, 2.608, 2.902, 3.196, 3.490, 3.784, 4.078, 4.373, 4.667, 4.961, 5}
	wattsScale = []float64{0, 5, 10, 10, 12.5, 20, 31.5, 43.3, 55.8, 70.5, 87.1, 105, 124.6, 148.3, 172.3, 200, 232, 250}
)

func scaled(scale []float64, raw int) float64 {
	at := float64(max(0, min(255, raw))) / 15
	i := min(int(at), len(scale)-2)
	return scale[i] + (at-float64(i))*(scale[i+1]-scale[i])
}

// OverS9 is an S-meter reading in dB over S9; S-units below it are 6 dB each.
func OverS9(raw int) float64 { return scaled(sScale, raw) }

func SWR(raw int) float64   { return scaled(swrScale, raw) }
func Watts(raw int) float64 { return scaled(wattsScale, raw) }
