// Package audit records who did what (SPEC §13.14).
//
// Which function to call depends on when the outcome is known:
//
//   - Record, for something that succeeded, writes in the transaction of the change,
//     so that there is a record exactly if there is a change.
//   - RecordEnd does the same for the end of something that takes long, which may have
//     failed.
//   - RecordFailure, for something that was refused or went wrong, writes outside the
//     transaction, which is about to be rolled back.
//   - Begin writes before the outcome is known, and Finish adds it. An attempt that
//     breaks off in between is still on record.
//
// The details of an entry are built from single, typed values. There is deliberately
// no way to record a whole request, which might contain a secret.
package audit
