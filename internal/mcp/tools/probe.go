package tools

import "encoding/json"

// Probe tool display text, shared with the SDK-native AddProbe.
const (
	probeTitle       = "SofaRPC Probe"
	probeDescription = "Open and close a TCP connection to the resolved server or an explicit address. This checks TCP reachability only. No BOLT handshake or service discovery occurs. For local configuration checks use sofarpc_doctor."
	probeSummary     = "Probe completed. Success only means the TCP transport path was reachable; it does not prove the remote interface or method exists."
)

// ProbeArgs are the arguments for sofarpc_probe.
type ProbeArgs struct {
	Server    string `json:"server,omitempty"`
	Address   string `json:"address,omitempty"`
	Service   string `json:"service,omitempty"`
	Project   string `json:"project,omitempty"`
	Profile   string `json:"profile,omitempty"`
	TimeoutMS int    `json:"timeoutMs,omitempty"`
}

var probeInputSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "server": {"type": "string", "description": "Optional configured server name."},
    "address": {"type": "string", "description": "Explicit host:port bypasses configured target selection. Omit when using server, project or profile."},
    "service": {"type": "string", "description": "Optional service FQN for labeling diagnostics."},
    "project": {"type": "string", "description": "Project alone uses its activeProfile when configured. Prefer the resolved server."},
    "profile": {"type": "string", "description": "Optional project profile name. Requires project when server is omitted."},
    "timeoutMs": {"type": "integer", "minimum": 1, "description": "Optional total timeout in milliseconds."}
  }
}`)
