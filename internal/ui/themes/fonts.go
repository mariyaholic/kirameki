package themes

import _ "embed"

//go:embed fonts/velvet/fraunces-standard-normal.ttf
var velvetFraunces []byte

//go:embed fonts/velvet/cormorant-garamond-600-italic.ttf
var velvetCormorant []byte

//go:embed fonts/velvet/epilogue-wght-normal.ttf
var velvetEpilogue []byte

//go:embed fonts/aurora/unbounded-wght-normal.ttf
var auroraUnbounded []byte

//go:embed fonts/aurora/chakra-petch-500-normal.ttf
var auroraChakra500 []byte

//go:embed fonts/aurora/chakra-petch-600-normal.ttf
var auroraChakra600 []byte

//go:embed fonts/ember/archivo-black-400-normal.ttf
var emberArchivoBlack []byte

//go:embed fonts/ember/instrument-sans-wght-normal.ttf
var emberInstrumentSans []byte

//go:embed fonts/yahoo/bricolage-grotesque-wght-normal.ttf
var yahooBricolage []byte

//go:embed fonts/yahoo/schibsted-grotesk-wght-normal.ttf
var yahooSchibsted []byte

//go:embed fonts/msn98/pixelify-sans-wght-normal.ttf
var msn98Pixelify []byte

//go:embed fonts/msn98/archivo-wght-normal.ttf
var msn98Archivo []byte

// DirectWrite's weight/stretch/style collection exposes these family names
// for the embedded faces. The theme names refer to the font projects.
func nativeFontFamily(name string) string {
	switch name {
	case "Fraunces":
		return "Fraunces 9pt NonWonky"
	case "Cormorant Garamond":
		return "Cormorant Garamond Light"
	case "Archivo Black":
		return "Archivo"
	case "Bricolage Grotesque":
		return "Bricolage Grotesque 96pt ExtraBold 14pt"
	case "Archivo":
		return "Archivo SemiBold"
	default:
		return name
	}
}
