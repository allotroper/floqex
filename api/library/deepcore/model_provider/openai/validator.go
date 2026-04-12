package openai

func (p *OpenAIProvider) Validate(base string) (err error) {
	if err = p.BaseProvider.Validate(base); err != nil {
		return
	}
	return
}
