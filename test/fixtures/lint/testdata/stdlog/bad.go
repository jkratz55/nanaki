package stdlog

import "log" // want depguard

func f() { log.SetFlags(0) }
