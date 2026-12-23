import { vi } from 'vitest';

const width = '600px';

/** Makes charts 600 pixels wide. They draw little without a size, and jsdom has no layout. */
export function giveChartsASize(): void {
  const original = window.getComputedStyle.bind(window);
  vi.spyOn(window, 'getComputedStyle').mockImplementation((element, pseudoElement) => {
    const style = original(element, pseudoElement);
    return style.width === '100%' ? withWidth(style) : style;
  });
}

function withWidth(style: CSSStyleDeclaration): CSSStyleDeclaration {
  return new Proxy(style, {
    get(target, name) {
      const value: unknown = name === 'width' ? width : Reflect.get(target, name);
      return typeof value === 'function' ? (value.bind(target) as unknown) : value;
    },
  });
}
