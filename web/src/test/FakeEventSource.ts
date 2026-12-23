/** An event stream that a test controls. jsdom has none. */
export class FakeEventSource extends EventTarget {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSED = 2;
  /** All streams of the current test, the oldest first. */
  static readonly opened: FakeEventSource[] = [];

  readyState = FakeEventSource.CONNECTING;

  constructor(readonly url: string) {
    super();
    FakeEventSource.opened.push(this);
  }

  /** The stream that was opened last. */
  static get latest(): FakeEventSource {
    const latest = FakeEventSource.opened.at(-1);
    if (latest === undefined) {
      throw new Error('no event stream was opened');
    }
    return latest;
  }

  close(): void {
    this.readyState = FakeEventSource.CLOSED;
  }

  /** The Portal accepts the stream. */
  open(): void {
    this.readyState = FakeEventSource.OPEN;
    this.dispatchEvent(new Event('open'));
  }

  /** The Portal reports something. */
  send(type: string, id = ''): void {
    this.dispatchEvent(new MessageEvent(type, { data: JSON.stringify({ id }) }));
  }

  /** The connection is lost, and the browser connects again by itself. */
  interrupt(): void {
    this.readyState = FakeEventSource.CONNECTING;
    this.dispatchEvent(new Event('error'));
  }

  /** The Portal answers with an error status, after which the browser gives up. */
  refuse(): void {
    this.readyState = FakeEventSource.CLOSED;
    this.dispatchEvent(new Event('error'));
  }
}
