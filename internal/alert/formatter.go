package alert

type DiscordWebhook struct {
	Embeds []Embed `json:"embeds"`
}

type Embed struct {
	Title       string     `json:"title"`
	URL         string     `json:"url"`
	Description string     `json:"description"`
	Color       int        `json:"color"`
	Fields      []Field    `json:"fields"`
	Footer      Footer     `json:"footer"`
	Image       EmbedImage `json:"image"`
}

type EmbedImage struct {
	URL string `json:"url"`
}

type Field struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline"`
}

type Footer struct {
	Text string `json:"text"`
}
