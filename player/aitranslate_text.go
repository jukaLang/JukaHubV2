package main

// aitranslate_text.go — JukaHub AI translating text the person typed or read,
// for the on-screen keyboard's Translate chip (vktranslate.go) and Chat's
// Translate action (chat_translate.go).
//
// JukaHub's AI is asked, not a third-party translation service: Groq with the
// person's key when there is one (the same models and model fallback chain the
// Chat tab uses), and the built-in offline model otherwise (Settings → Voice &
// AI → Offline answers). With neither, the error names the two ways to get one
// rather than pretending to translate.
//
// The text goes to the AI only when the person presses Translate; nothing is
// stored by this file. The answer is cleaned of a  thinking block and of the
// wrappers a small model likes to add ("Here is the translation: …").

import (
	"context"
	"errors"
	"strings"
)

// aiTextLang is one language a translation can go into.
type aiTextLang struct {
	Code    string // JukaHub's UI code where it has one, else ISO 639-1 / BCP-47
	English string // the name the model is given
	Native  string // the name in its own language, on screen
}

// aiTextLangs is what the keyboard's and Chat's Translate pickers list, in the
// order they list it: JukaHub's own languages first, then the rest.
var aiTextLangs = []aiTextLang{
	{Code: "en", English: "English", Native: "English"},
	{Code: "es", English: "Spanish", Native: "Español"},
	{Code: "pt-BR", English: "Brazilian Portuguese", Native: "Português (Brasil)"},
	{Code: "fr", English: "French", Native: "Français"},
	{Code: "de", English: "German", Native: "Deutsch"},
	{Code: "it", English: "Italian", Native: "Italiano"},
	{Code: "ru", English: "Russian", Native: "Русский"},
	{Code: "uk", English: "Ukrainian", Native: "Українська"},
	{Code: "ja", English: "Japanese", Native: "日本語"},
	{Code: "ko", English: "Korean", Native: "한국어"},
	{Code: "zh-CN", English: "Simplified Chinese", Native: "简体中文"},
	{Code: "zh-TW", English: "Traditional Chinese", Native: "繁體中文"},
	{Code: "nl", English: "Dutch", Native: "Nederlands"},
	{Code: "sv", English: "Swedish", Native: "Svenska"},
	{Code: "no", English: "Norwegian", Native: "Norsk"},
	{Code: "da", English: "Danish", Native: "Dansk"},
	{Code: "fi", English: "Finnish", Native: "Suomi"},
	{Code: "pl", English: "Polish", Native: "Polski"},
	{Code: "cs", English: "Czech", Native: "Čeština"},
	{Code: "el", English: "Greek", Native: "Ελληνικά"},
	{Code: "tr", English: "Turkish", Native: "Türkçe"},
	{Code: "ro", English: "Romanian", Native: "Română"},
	{Code: "hu", English: "Hungarian", Native: "Magyar"},
	{Code: "ar", English: "Arabic", Native: "العربية"},
	{Code: "hi", English: "Hindi", Native: "हिन्दी"},
	{Code: "th", English: "Thai", Native: "ไทย"},
	{Code: "vi", English: "Vietnamese", Native: "Tiếng Việt"},
	{Code: "id", English: "Indonesian", Native: "Bahasa Indonesia"},
	{Code: "he", English: "Hebrew", Native: "עברית"},
}

// aiTextLangFor finds the language a code or an English name names: a picker
// hands a code, and a saved system language is a code too.
func aiTextLangFor(code string) (aiTextLang, bool) {
	code = strings.TrimSpace(code)
	want := strings.ToLower(code)
	if want == "" {
		return aiTextLang{}, false
	}
	// "pt" is Brazilian Portuguese here, as it is in JukaHub's catalogues;
	// "zh" is Simplified Chinese.
	bare := want
	if i := strings.IndexByte(bare, '-'); i > 0 {
		bare = bare[:i]
	}
	for _, l := range aiTextLangs {
		if strings.ToLower(l.Code) == want {
			return l, true
		}
	}
	for _, l := range aiTextLangs {
		if strings.ToLower(l.Code) == bare || strings.ToLower(l.English) == want {
			return l, true
		}
	}
	// An unknown code is still a language the model can be asked for: its name
	// stays the code, which every model reads, and the picker keeps the order.
	return aiTextLang{Code: code, English: code, Native: strings.ToUpper(code)}, true
}

// aiTextLangName names a language in English for the model's instruction.
func aiTextLangName(code string) string {
	if l, ok := aiTextLangFor(code); ok && strings.TrimSpace(l.English) != "" {
		return l.English
	}
	return code
}

// aiTranslatePrompt is the words the model is given. Small offline models
// follow "answer with the translation only" best when the text is fenced by
// clear markers, so it is.
func aiTranslatePrompt(text, code string) string {
	name := aiTextLangName(code)
	return "Translate the text between the markers into " + name + ". " +
		"Answer with the translation only: no notes, no explanation, no quotes, no markers. " +
		"Keep the meaning, tone and line breaks. If the text is already in " + name + ", answer with it unchanged.\n\n" +
		"---\n" + text + "\n---"
}

// aiTranslateSystemPrompt is the system message Groq is given.
func aiTranslateSystemPrompt() string {
	return "You are JukaHub's translator. You translate the text the person gives you and answer with the translation only."
}

// aiTranslateClean strips what a model adds around a translation: a
//
//	thinking block, a leading "Translation:" or "Here is the translation:" line,
//
// and the fence or quotes it may wrap the answer in.
func aiTranslateClean(reply string) string {
	out := strings.TrimSpace(chatStripThink(reply))
	if out == "" {
		return ""
	}
	// A leading label line, as in "Translation:\nHallo".
	if i := strings.IndexByte(out, '\n'); i > 0 && i < 60 {
		head := strings.ToLower(strings.TrimSpace(out[:i]))
		head = strings.TrimSuffix(head, ":")
		if strings.HasPrefix(head, "translation") || strings.HasPrefix(head, "english") ||
			strings.HasPrefix(head, "here is") || strings.HasPrefix(head, "here's") {
			out = strings.TrimSpace(out[i+1:])
		}
	}
	// A fenced answer.
	if strings.HasPrefix(out, "```") {
		out = strings.TrimPrefix(out, "```")
		if i := strings.IndexByte(out, '\n'); i >= 0 && !strings.Contains(out[:i], "\n") && len(out[:i]) <= 16 {
			out = out[i+1:]
		}
		out = strings.TrimSuffix(strings.TrimSpace(out), "```")
		out = strings.TrimSpace(out)
	}
	// A whole answer wrapped in matching quotes. Runes, so the curly quotes a
	// model may pick are one character each.
	if r := []rune(out); len(r) >= 2 {
		first, last := r[0], r[len(r)-1]
		if (first == '"' && last == '"') || (first == '“' && last == '”') || (first == '«' && last == '»') {
			inner := string(r[1 : len(r)-1])
			if !strings.ContainsAny(inner, "\"“”«»") {
				out = strings.TrimSpace(inner)
			}
		}
	}
	return out
}

// aiTranslateAvailable reports whether JukaHub's AI can translate right now:
// a Groq key, or the built-in offline model installed.
func aiTranslateAvailable() bool {
	return strings.TrimSpace(groqAPIKey()) != "" || offlineAIReady()
}

// aiTranslateUnavailable names the two ways to give JukaHub AI, and only the
// ones this device could actually take. It is what the person is told when a
// translation is asked for with neither.
func aiTranslateUnavailable() string {
	if offlineAISupported() {
		return "Translation needs JukaHub's AI: add a Groq API key in Settings → General → Groq API key, or install Offline answers under Settings → Voice & AI."
	}
	return "Translation needs JukaHub's AI: add a Groq API key in Settings → General → Groq API key."
}

// errAITranslateUnavailable is the error aiTranslateText answers when there is
// no AI to ask.
var errAITranslateUnavailable = errors.New("no AI to translate with")

// aiTranslateText translates text into the language code asks for. Groq is
// asked when a key is set (the Chat tab's models and their fallback chain),
// the built-in offline model otherwise. Blocking: call it from a goroutine;
// cancelling ctx stops it. It answers the unchanged text when the model answers
// nothing usable, so a caller never replaces a field with an empty string.
func aiTranslateText(ctx context.Context, text, code string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	prompt := aiTranslatePrompt(text, code)
	if key := strings.TrimSpace(groqAPIKey()); key != "" {
		messages := []map[string]string{
			{"role": "system", "content": aiTranslateSystemPrompt()},
			{"role": "user", "content": prompt},
		}
		reply, err := chatGroqAskCtx(ctx, key, groqCandidatesFor(groqModel()), messages, nil)
		if err != nil {
			return "", err
		}
		if out := aiTranslateClean(reply); out != "" {
			return out, nil
		}
		return text, nil
	}
	if !offlineAIReady() {
		return "", errAITranslateUnavailable
	}
	reply, err := offlineAIAnswerPrompt(ctx, prompt, nil)
	if err != nil {
		return "", err
	}
	if out := aiTranslateClean(reply); out != "" {
		return out, nil
	}
	return text, nil
}
