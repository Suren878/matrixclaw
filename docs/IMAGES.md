# Images

The assistant draws pictures and edits the ones you send: "draw a lighthouse
at night", or a photo with "dress him as a king". The `image` module gives it
the `generate_image` tool, which works with
any configured provider that serves the OpenAI images API
(`POST <base_url>/images/generations`): OpenAI, xAI, a self-hosted
OpenAI-compatible server, and Gemini through its `/openai` path. Anthropic and
Codex providers generate no images and are not offered.

An external agent that draws with its own tools can make the images
instead. Of the built-in agents only Codex does (its image generation tool,
with the ChatGPT sign-in of the Codex CLI); Claude Code does not and is not
offered. See [External agents](EXTERNAL_AGENTS.md) to install and enable one.

## Setup

`/modules` -> Image generation:

- **Provider**: one of the configured providers, or an installed and enabled
  external agent that draws, shown as "Codex (external agent)". A provider's
  API key and base URL are used as they are; the module stores no key of its
  own.
- **Model**: picked from the provider's `/models` list, or typed when the
  provider does not list its models. It is independent of the chat model, so
  one provider can chat with one model and draw with another. An agent draws
  with its own image model and has no model setting.
- **Size**: `WIDTHxHEIGHT` sent with every request; empty leaves the size to
  the provider.
- **Enabled**: the tool is offered only while the module is on and the
  provider has its key.

In setup.json:

```json
"modules": {
  "image": {"enabled": true, "provider": "openai", "model": "gpt-image-1", "size": "1024x1024"}
}
```

With an agent, `"provider": "agent:codex-app"` and no model.

### Codex

Each call runs one `codex exec --json --sandbox read-only` turn in an empty
temporary directory, asking for exactly one image from Codex's image
generation tool. Images to edit go in with `--image`; the size is asked for
in the prompt, and Codex may round it to a size its model makes (1536x1024,
for one). The image is read from where Codex saves it,
`$CODEX_HOME/generated_images/<thread id>/` (`~/.codex` by default), and
Codex keeps its copy. A turn takes about half a minute and counts against the
ChatGPT plan's image limits.

## Choosing in chat

The assistant asks which image provider to use the first time, then remembers
that shared choice across sessions and restarts. Ask it to use another
configured provider or drawing agent to change it. A provider also needs an
image model ID, such as `qwen-image` where supported. Changing the provider
through `/modules` is also available. `select_image_generator` saves the
shared choice and is subject to tool permissions.

## `generate_image`

```text
prompt  what the image shows, or what to change (required)
size    optional WIDTHxHEIGHT for this image
images  optional storage paths of up to 4 images to edit or use as references
```

- Without `images` the call goes to `images/generations` and draws from
  scratch. With them it goes to `images/edits` as a multipart form (`image`,
  or `image[]` for several), the way the OpenAI API takes edits. A provider
  without that endpoint answers with an error saying so; the assistant does not
  fall back to drawing from scratch. An agent gets the images as files and
  edits the first one.
- Paths are read from temporary storage, else from saved storage, so a photo
  the user attached in Telegram or an image generated earlier can be edited by
  a chat model that cannot see images itself.
- Each call asks for approval unless a permission rule allows it
  (`generate_image` in `/permissions`).
- One image per call. The answer may carry base64 or a URL; a URL is
  downloaded at once. Requests time out after 5 minutes, images are at most
  50 MB.
- The image is saved to temporary storage under `images/`; the result names
  the path, so the assistant can keep it with `storage_save_temp` or send it again
  with `send_file`.
- In a Telegram chat it is also sent as a photo; one larger than Telegram's
  10 MB photo limit goes as a document.

## Photos you send

A photo sent in Telegram is saved to temporary storage under
`telegram/images/` and attached to your message. Replying to an earlier photo,
the assistant's own pictures included, attaches it again, so a reply "make it
blue" edits that picture.

- A chat model with image input sees the photo itself.
- A model without image input does not see it, but its message names the
  file's path, so the model can still hand the photo to a tool: edit it with
  `generate_image` (`images`), save it with `storage_save_temp`, or send it
  back with `send_file`.
- Editing needs a provider with `images/edits`. Where the image provider has
  none, the assistant says so; with a subagent that can see images it may
  offer a new picture drawn from a description of the photo instead, and says
  that it is not an edit of the original.

## Images tools return

An image a tool returns (a browser screenshot from an MCP server, say) is
saved to temporary storage under `tool-images/<session>/` and the session's
history refers to it by path, like a photo you send; it reaches a model with
image input with the tool's result. Once temporary storage has removed it,
the model is told it is no longer available.
