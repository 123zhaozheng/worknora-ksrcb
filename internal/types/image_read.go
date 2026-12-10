package types

// Image read prompts bound ordinary descriptions and reserve transcription for full reads.
const (
	ImageReadBriefPrompt = "Describe this image in at most 120 words. " +
		"Include its type, key labels, numbers and relationships. " + ImageReadChartPrompt +
		"Do not transcribe long passages. Say when content is illegible; do not guess. Plain text only."
	ImageReadFullPrompt = "Read this image closely. Transcribe readable text and all chart/table values; " +
		"describe diagram elements and relationships. " + ImageReadChartPrompt +
		"Mark illegible content rather than guessing. Plain text only."
	// Chart observations must preserve the spatial mapping lost by linear OCR.
	ImageReadChartPrompt = "For charts and tables, associate every reported value with its category, " +
		"series/legend and unit, using one labelled row per category. Distinguish axis tick labels from data values. " +
		"Never infer these associations from text reading order; mark ambiguous labels or values as unclear. " +
		"Keep observed values separate from estimates or calculations. "
	ImageReadFocusRunes = 300
)
