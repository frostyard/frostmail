// The exact new-message body from drafts.Create in internal/engine/compose.go.
// Match Go's strings.TrimSpace (Unicode White_Space); do not trim the signature
// itself or infer its location in a body that may contain the user's writing.
export function newMessageBody(signature: string): string {
  const blank = "<p><br></p>";
  return /^\p{White_Space}*$/u.test(signature) ? blank : blank + blank + signature;
}
