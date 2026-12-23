/** What to call somebody. The Portal does not know the name of those who have never signed in. */
export function personName({ name, email }: { name: string; email: string }): string {
  return name === '' ? email : name;
}
