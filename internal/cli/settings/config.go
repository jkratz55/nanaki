package settings

import "slices"

// Context is a Portal that somebody works with.
type Context struct {
	Name   string `json:"name"`
	Server string `json:"server"` // its address, without a slash at the end
}

// Config says which contexts there are.
type Config struct {
	CurrentContext string    `json:"currentContext"`
	Contexts       []Context `json:"contexts"`
}

// Context returns the context with a name.
func (c Config) Context(name string) (Context, bool) {
	return c.find(func(context Context) bool { return context.Name == name })
}

// ContextOf returns the context for a server, preferably the current one.
func (c Config) ContextOf(server string) (Context, bool) {
	if current, found := c.Context(c.CurrentContext); found && current.Server == server {
		return current, true
	}
	return c.find(func(context Context) bool { return context.Server == server })
}

// With returns the config with one context added or replaced, which becomes the current one.
func (c Config) With(context Context) Config {
	others := slices.DeleteFunc(slices.Clone(c.Contexts), func(other Context) bool { return other.Name == context.Name })
	return Config{CurrentContext: context.Name, Contexts: append(others, context)}
}

func (c Config) find(isWanted func(Context) bool) (Context, bool) {
	index := slices.IndexFunc(c.Contexts, isWanted)
	if index < 0 {
		return Context{}, false
	}
	return c.Contexts[index], true
}
