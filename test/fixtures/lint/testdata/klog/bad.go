package klog

import "k8s.io/klog/v2" // want depguard

func f() { klog.Flush() }
