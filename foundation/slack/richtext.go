package slack

type RichTextStyle struct {
	Bold   bool `json:"bold"`
	Italic bool `json:"italic"`
}

type RichTextElement any

type RichTextSection struct {
	Type     string            `json:"type"`
	Elements []RichTextElement `json:"elements"`
}

type RichTextText struct {
	Type  string        `json:"type"`
	Text  string        `json:"text"`
	Style RichTextStyle `json:"style"`
}

type RichTextLink struct {
	Type  string        `json:"type"`
	Text  string        `json:"text"`
	Style RichTextStyle `json:"style"`
	URL   string        `json:"url"`
}

type RichTextList struct {
	Type     string            `json:"type"`
	Style    string            `json:"style"`
	Indent   int               `json:"indent"`
	Elements []RichTextElement `json:"elements"`
}

type StyleOpt func(style RichTextStyle) RichTextStyle

func StyleOptBold(style RichTextStyle) RichTextStyle {
	style.Bold = true
	return style
}

func StyleOptItalic(style RichTextStyle) RichTextStyle {
	style.Italic = true
	return style
}

func NewRichTextText(text string, opts ...StyleOpt) RichTextText {
	style := RichTextStyle{}
	for _, opt := range opts {
		style = opt(style)
	}
	return RichTextText{
		Type:  "text",
		Text:  text,
		Style: style,
	}
}

func NewRichTextLink(text, url string, opts ...StyleOpt) RichTextLink {
	style := RichTextStyle{}
	for _, opt := range opts {
		style = opt(style)
	}
	return RichTextLink{
		Type:  "link",
		URL:   url,
		Text:  text,
		Style: style,
	}
}

func NewRichTextList(indent int, elements ...RichTextElement) RichTextList {
	return RichTextList{
		Type:     "rich_text_list",
		Style:    "bullet",
		Indent:   indent,
		Elements: elements,
	}
}

func NewRichTextSection(elements ...RichTextElement) RichTextSection {
	return RichTextSection{
		Type:     "rich_text_section",
		Elements: elements,
	}
}

func PlainRichTextSection(text string, opts ...StyleOpt) RichTextSection {
	return NewRichTextSection(NewRichTextText(text, opts...))
}
