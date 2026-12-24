# Prompts

An organization's prompts, with versions and rollback. The reasons are in [ADR-0023](../../../docs/adr/0023-prompt-registry.md), the customer guide is [Prompts](../../../tokevo-docs/content/docs/getting-started/prompts.mdx).

| Method and path | Who | What |
|---|---|---|
| `GET /v1/prompts` | Any member or API key | Prompts with their live and latest version |
| `GET /v1/prompts/{name}` | Any member or API key | The live version, or `?version=3` |
| `GET /v1/prompts/{name}/versions` | Any member or API key | The newest 200 versions |
| `POST /v1/admin/active-org/prompts` | `org.admin` | Create a prompt: `name`, `description`, `text`, `note`. Version 1 is live |
| `POST /v1/admin/active-org/prompts/{name}/versions` | `org.admin` | Add a version: `text`, `note`, `live` |
| `PUT /v1/admin/active-org/prompts/{name}/live` | `org.admin` | Choose the live version: `{"version": 2}` |
| `DELETE /v1/admin/active-org/prompts/{name}` | `org.admin` | Delete the prompt and its versions |

The gateway refuses an inference API key on the `active-org` paths with `403`; use a management key or a session.

## Limits

| What | Limit |
|---|---|
| Name | 1 to 48 lowercase letters, digits, `.`, `-` or `_` |
| Text | 64 KB of UTF-8 |
| Prompts in an organization | 500 |
| Note, description | 200 and 300 characters |

## Behaviour

- Text equal to the latest version adds no version; with `live` it makes the latest version live.
- Two people who save at once get two versions, in the order the database takes them.
- A read allows the client to keep the answer for 60 seconds (`Cache-Control`).
- `variables` lists the names in double braces. Tokevo does not fill them in.
- Create, version, live and delete are in the audit log under `organization_prompts`, with version numbers and without the text.

Prompts are in `prompts` and `prompt_versions` in core's schema.
