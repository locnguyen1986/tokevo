# tokevo-services/services/core/internal/handlers/inference/image: tests

## handler_test.go

### `catalogResolver`

catalogResolver knows one model under its catalog id and one alias of it.

### `recordingForwarder`

recordingForwarder keeps the forward it was handed and answers like the Images API does: a JSON body with the images and a usage block.

### `capturing`

capturing wraps the real forward so a test can see the Admission it was handed as well as what reached the forwarder.

### `buildEditForm`

buildEditForm is OpenAI's /images/edits request: a multipart form with the image file(s), the prompt and the model.

### `TestEdit_ForwardsTheMultipartFormWithOnlyTheModelRewritten`

- `if adm.EstimatedInputTokens <= 0 || adm.EstimatedInputTokens > 64 {`: The image bytes are not a prompt: the input estimate covers the text fields only.

### `TestImagesAdmissionPricesTheDeclaredCount`

The admission an image forward makes prices images, not output tokens, and a count over the cap is unboundable rather than clamped (the bytes are the customer's). Pinned here against the real passthrough translation so the handler's Admission and the gate request cannot drift apart.

## multipart_test.go

### `TestMultipartScreen_ProjectsThePromptAndSplicesTheMaskBack`

Guardrails read JSON; the form is shown to them as the generation object it would have been, and a masked prompt is spliced back into the form's prompt part with every other byte untouched.
