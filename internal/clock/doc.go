// Package clock lets code that depends on the current time be tested without
// waiting for it.
//
// Types that compare against "now" take a Clock in their constructor: System
// in production, a Fake in tests. The interface is deliberately limited to Now.
// Code that sleeps or uses timers in goroutines is tested with the standard
// library's testing/synctest instead, which makes every timer virtual, so this
// package does not reproduce the time package's timers and tickers.
package clock
