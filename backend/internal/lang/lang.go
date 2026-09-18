// Package lang holds the language table shared by the recognizer settings (browser), the
// translation providers and the Azure Speech voices.
package lang

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Language describes one supported language.
//
//	Recog      BCP-47 tag for the browser Web Speech recognizer
//	Gtx        code for the free Google endpoint
//	AzureStt   Azure Speech locale for recognition
//	AzureVoice Azure neural voice for synthesis
//	AzureTr    Azure Translator code when it differs from the key
type Language struct {
	Name       string `json:"name"`
	Group      string `json:"group"`
	Recog      string `json:"recog"`
	Gtx        string `json:"gtx"`
	AzureStt   string `json:"azureStt"`
	AzureVoice string `json:"azureVoice"`
	AzureTr    string `json:"azureTr,omitempty"`
}

type entry struct {
	code string
	lang Language
}

// Curated order: main call languages first, then by region. The order is what the UI shows.
var ordered = []entry{
	{"hi", Language{Name: "Hindi / Hinglish", Group: "Main", Recog: "hi-IN", Gtx: "hi", AzureStt: "hi-IN", AzureVoice: "hi-IN-SwaraNeural"}},
	{"en", Language{Name: "English", Group: "Main", Recog: "en-IN", Gtx: "en", AzureStt: "en-IN", AzureVoice: "en-IN-NeerjaNeural"}},
	{"ko", Language{Name: "Korean", Group: "Main", Recog: "ko-KR", Gtx: "ko", AzureStt: "ko-KR", AzureVoice: "ko-KR-SunHiNeural"}},

	{"mr", Language{Name: "Marathi", Group: "India", Recog: "mr-IN", Gtx: "mr", AzureStt: "mr-IN", AzureVoice: "mr-IN-AarohiNeural"}},
	{"gu", Language{Name: "Gujarati", Group: "India", Recog: "gu-IN", Gtx: "gu", AzureStt: "gu-IN", AzureVoice: "gu-IN-DhwaniNeural"}},
	{"bn", Language{Name: "Bengali", Group: "India", Recog: "bn-IN", Gtx: "bn", AzureStt: "bn-IN", AzureVoice: "bn-IN-TanishaaNeural"}},
	{"ta", Language{Name: "Tamil", Group: "India", Recog: "ta-IN", Gtx: "ta", AzureStt: "ta-IN", AzureVoice: "ta-IN-PallaviNeural"}},
	{"te", Language{Name: "Telugu", Group: "India", Recog: "te-IN", Gtx: "te", AzureStt: "te-IN", AzureVoice: "te-IN-ShrutiNeural"}},
	{"kn", Language{Name: "Kannada", Group: "India", Recog: "kn-IN", Gtx: "kn", AzureStt: "kn-IN", AzureVoice: "kn-IN-SapnaNeural"}},
	{"ml", Language{Name: "Malayalam", Group: "India", Recog: "ml-IN", Gtx: "ml", AzureStt: "ml-IN", AzureVoice: "ml-IN-SobhanaNeural"}},
	{"pa", Language{Name: "Punjabi", Group: "India", Recog: "pa-Guru-IN", Gtx: "pa", AzureStt: "pa-IN", AzureVoice: "pa-IN-VaaniNeural"}},
	{"ur", Language{Name: "Urdu", Group: "India", Recog: "ur-IN", Gtx: "ur", AzureStt: "ur-IN", AzureVoice: "ur-IN-GulNeural"}},

	{"ja", Language{Name: "Japanese", Group: "Asia", Recog: "ja-JP", Gtx: "ja", AzureStt: "ja-JP", AzureVoice: "ja-JP-NanamiNeural"}},
	{"zh", Language{Name: "Chinese (Mandarin, Simplified)", Group: "Asia", Recog: "zh-CN", Gtx: "zh-CN", AzureStt: "zh-CN", AzureVoice: "zh-CN-XiaoxiaoNeural", AzureTr: "zh-Hans"}},
	{"id", Language{Name: "Indonesian", Group: "Asia", Recog: "id-ID", Gtx: "id", AzureStt: "id-ID", AzureVoice: "id-ID-GadisNeural"}},
	{"vi", Language{Name: "Vietnamese", Group: "Asia", Recog: "vi-VN", Gtx: "vi", AzureStt: "vi-VN", AzureVoice: "vi-VN-HoaiMyNeural"}},
	{"th", Language{Name: "Thai", Group: "Asia", Recog: "th-TH", Gtx: "th", AzureStt: "th-TH", AzureVoice: "th-TH-PremwadeeNeural"}},
	{"ar", Language{Name: "Arabic", Group: "Asia", Recog: "ar-SA", Gtx: "ar", AzureStt: "ar-SA", AzureVoice: "ar-SA-ZariyahNeural"}},
	{"tr", Language{Name: "Turkish", Group: "Asia", Recog: "tr-TR", Gtx: "tr", AzureStt: "tr-TR", AzureVoice: "tr-TR-EmelNeural"}},

	{"es", Language{Name: "Spanish", Group: "Europe", Recog: "es-ES", Gtx: "es", AzureStt: "es-ES", AzureVoice: "es-ES-ElviraNeural"}},
	{"fr", Language{Name: "French", Group: "Europe", Recog: "fr-FR", Gtx: "fr", AzureStt: "fr-FR", AzureVoice: "fr-FR-DeniseNeural"}},
	{"de", Language{Name: "German", Group: "Europe", Recog: "de-DE", Gtx: "de", AzureStt: "de-DE", AzureVoice: "de-DE-KatjaNeural"}},
	{"pt", Language{Name: "Portuguese (Brazil)", Group: "Europe", Recog: "pt-BR", Gtx: "pt", AzureStt: "pt-BR", AzureVoice: "pt-BR-FranciscaNeural"}},
	{"it", Language{Name: "Italian", Group: "Europe", Recog: "it-IT", Gtx: "it", AzureStt: "it-IT", AzureVoice: "it-IT-ElsaNeural"}},
	{"nl", Language{Name: "Dutch", Group: "Europe", Recog: "nl-NL", Gtx: "nl", AzureStt: "nl-NL", AzureVoice: "nl-NL-ColetteNeural"}},
	{"ru", Language{Name: "Russian", Group: "Europe", Recog: "ru-RU", Gtx: "ru", AzureStt: "ru-RU", AzureVoice: "ru-RU-SvetlanaNeural"}},
}

var byCode = map[string]Language{}

// Codes lists every supported code in display order.
var Codes []string

func init() {
	for _, e := range ordered {
		byCode[e.code] = e.lang
		Codes = append(Codes, e.code)
	}
}

// Get returns the language for a code.
func Get(code string) (Language, bool) {
	l, ok := byCode[code]
	return l, ok
}

// Must returns the language for a known code (empty Language otherwise).
func Must(code string) Language { return byCode[code] }

// Table marshals the whole language map in display order (Go maps would sort keys).
type Table struct{}

// MarshalJSON writes {"hi":{...},"en":{...},...} in curated order.
func (Table) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, e := range ordered {
		if i > 0 {
			buf.WriteByte(',')
		}
		k, _ := json.Marshal(e.code)
		v, err := json.Marshal(e.lang)
		if err != nil {
			return nil, err
		}
		buf.Write(k)
		buf.WriteByte(':')
		buf.Write(v)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// Normalize maps "ko", "KO", "ko-KR", "zh-Hans" or "ko_KR" to a supported code, else fallback.
// An empty fallback means "unknown".
func Normalize(code, fallback string) string {
	c := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(code), "_", "-"))
	if c == "" {
		return fallback
	}
	if _, ok := byCode[c]; ok {
		return c
	}
	for _, k := range Codes {
		if tr := byCode[k].AzureTr; tr != "" && strings.ToLower(tr) == c {
			return k
		}
	}
	if len(c) >= 2 {
		if _, ok := byCode[c[:2]]; ok {
			return c[:2]
		}
	}
	return fallback
}

// DefaultPartner is the language used for "the other side" when nothing else is known.
func DefaultPartner(lang string) string {
	if lang == "ko" {
		return "hi"
	}
	return "ko"
}

// Description lists "code=Name" pairs for prompts.
func Description() string {
	parts := make([]string, 0, len(Codes))
	for _, c := range Codes {
		parts = append(parts, c+"="+byCode[c].Name)
	}
	return strings.Join(parts, ", ")
}
