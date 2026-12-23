// Package portal calls the API of a Portal with the generated client (SPEC §16.1). It adds
// what every call needs: the user's token, errors that say what the Portal has said, and the
// answer as it was received, for output in JSON.
//
// The entry points are New and Read:
//
//	instance, err := portal.Read[apiclient.InstanceDetail](client.GetInstance(ctx, id))
package portal
