// Package chart turns a RedisInstance into the complete set of Kubernetes
// objects that make it up (SPEC §8.3, §8.5, §8.6).
//
// Builder is the entry point. It maps the instance to values of the redis-ha
// chart embedded in this package, renders the chart, corrects what the chart
// cannot express through values, and adds the objects Nanaki builds itself.
//
// Nothing here talks to a cluster, except DiscoverCapabilities; building is a
// pure function of its input. Applying the objects is the job of package apply.
//
// The directory embedded holds the unmodified chart. Never edit it: change the
// values or the post-processing instead, and see SPEC §8.16 for upgrades.
package chart
