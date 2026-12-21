package instancespec

// Engine is the database software an instance runs.
type Engine string

// Supported engines.
const (
	EngineRedis     Engine = "redis"
	EngineDragonfly Engine = "dragonfly"
)

// IsValid reports whether e is a supported engine.
func (e Engine) IsValid() bool {
	return e == EngineRedis || e == EngineDragonfly
}
