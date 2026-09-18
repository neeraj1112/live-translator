package translate

import (
	"strings"
	"unicode"
)

// Romanized Hindi function words and very common verbs. Deliberately excludes tokens that are
// also English words ("to", "do", "main", "the", "me", "hi", "par", "na") so that a plain
// English sentence typed in a Hindi tab is not mistaken for Hinglish.
var romanHindiWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`
		hai hain ho hoga hogi honge tha thi kar karo karna karta karti karte karein karenge kiya kijiye
		raha rahi rahe nahi nahin kya kyu kyun kyon ka ki ke ko mein aur ya toh tak bhi abhi kal aaj kab
		kaise kahan kaun yeh woh hum tum aap aapko aapka mera meri mere apna apni sab kuch bahut bhai
		jab tab agar lekin phir fir bata batao bataye dena denge diya dijiye liya lenge chahiye wala
		wale wali gaya gayi gaye hua hui hue matlab thoda zyada sahi theek thik accha acha kaam jayega
		jayenge sakta sakte sakti pata lagta lagti lagte samajh samjha bolo bola boliye dekho dekha
		dekhte sunna suno suna wapas jaldi der abhi kabhi shayad zaroor bilkul haan nahi jee ji
	`) {
		romanHindiWords[w] = true
	}
}

// scriptHint names the language a text's script makes obvious, or "" for Latin/unknown script.
// declared breaks ties between languages sharing a script (Devanagari: hi/mr, Arabic: ar/ur).
// Auto-detection is unreliable on short mixed-script fragments (Azure once called Devanagari
// "Bulgarian" and returned the text untranslated), while the script itself never lies.
func scriptHint(text, declared string) string {
	counts := map[string]int{}
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Devanagari, r):
			counts["deva"]++
		case unicode.Is(unicode.Hangul, r):
			counts["ko"]++
		case unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
			counts["ja"]++
		case unicode.Is(unicode.Han, r):
			counts["han"]++
		case unicode.Is(unicode.Thai, r):
			counts["th"]++
		case unicode.Is(unicode.Arabic, r):
			counts["arab"]++
		case unicode.Is(unicode.Cyrillic, r):
			counts["ru"]++
		case unicode.Is(unicode.Bengali, r):
			counts["bn"]++
		case unicode.Is(unicode.Gujarati, r):
			counts["gu"]++
		case unicode.Is(unicode.Tamil, r):
			counts["ta"]++
		case unicode.Is(unicode.Telugu, r):
			counts["te"]++
		case unicode.Is(unicode.Kannada, r):
			counts["kn"]++
		case unicode.Is(unicode.Malayalam, r):
			counts["ml"]++
		case unicode.Is(unicode.Gurmukhi, r):
			counts["pa"]++
		}
	}
	best, n := "", 0
	for k, c := range counts {
		if c > n {
			best, n = k, c
		}
	}
	switch best {
	case "":
		return ""
	case "deva":
		if declared == "mr" {
			return "mr"
		}
		return "hi"
	case "arab":
		if declared == "ur" {
			return "ur"
		}
		return "ar"
	case "han":
		if counts["ja"] > 0 {
			return "ja" // kanji next to kana is Japanese
		}
		return "zh"
	default:
		return best
	}
}

// looksRomanizedHindi reports whether Latin-script text reads like Hinglish: no Devanagari,
// and at least two distinct romanized Hindi words among its tokens. Used to tell Azure
// Translator the source is hi-Latn, because its auto-detect often calls Hinglish "English"
// and then leaves the Hindi words untranslated.
func looksRomanizedHindi(text string) bool {
	for _, r := range text {
		if unicode.Is(unicode.Devanagari, r) {
			return false // already Hindi script: the script hint handles it
		}
	}
	tokens := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) })
	hits := map[string]bool{}
	for _, tok := range tokens {
		if romanHindiWords[tok] {
			hits[tok] = true
		}
	}
	// Two markers in a sentence, or one in a short fragment ("Start karte." is Hindi, not German).
	return len(hits) >= 2 || (len(hits) == 1 && len(tokens) <= 4)
}
