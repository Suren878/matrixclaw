package webtools

import "encoding/json"

var (
	httpRequestInputSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "url": {"type": "string", "description": "Public API URL; use HTTPS with credentials"},
    "method": {"type": "string", "enum": ["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"], "description": "HTTP method, default GET"},
    "headers": {"type": "object", "additionalProperties": {"type": "string"}, "description": "Request headers authorized by the user for this endpoint. Use plain JSON property names, e.g. {\"X-Agent-Key\":\"<key>\"}. Do not put literal shell quotes around names such as 'X-Agent-Key'."},
    "body": {"type": "string", "description": "Raw request body, up to 1 MiB; valid JSON defaults to Content-Type application/json"},
    "timeout_seconds": {"type": "integer", "minimum": 1, "maximum": 60, "description": "Request timeout, default 30 seconds"}
  },
  "required": ["url"],
  "additionalProperties": false
}`)
	webFetchInputSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "url": {"type": "string", "description": "URL to fetch (http or https)"}
  },
  "required": ["url"],
  "additionalProperties": false
}`)
	webSearchInputSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "query": {"type": "string", "description": "Search query"},
    "limit": {"type": "integer", "minimum": 1, "maximum": 20, "description": "Number of results (default 8)"}
  },
  "required": ["query"],
  "additionalProperties": false
}`)
)
