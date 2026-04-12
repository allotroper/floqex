package knowledge

func AutomaticRules() (rules Rules) {
	rules = Rules{}
	rules.PreProcessingRules = []PreProcessingRule{
		{Rule: "remove_extra_spaces", Enable: true},
		{Rule: "remove_urls_emails", Enable: true},
	}

	rules.Segmentation = Segmentation{
		Separator:    "\n",
		ChunkOverlap: 50,
		MaxTokens:    500,
	}

	return
}
