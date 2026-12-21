package slog

import "log/slog" // want depguard

func f() { slog.Info("x") }
