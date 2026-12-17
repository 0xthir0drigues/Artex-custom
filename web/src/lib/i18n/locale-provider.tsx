"use client";

import * as React from "react";

import { type AppLocale, DEFAULT_LOCALE, LOCALE_STORAGE_KEY, normalizeLocale, translateMessage } from "./catalog";
import { type MessageKey, type MessageValues, translateKey } from "./messages";

type LocaleContextValue = {
  locale: AppLocale;
  setLocale: (locale: AppLocale) => void;
  t: (key: MessageKey, values?: MessageValues) => string;
};

const LocaleContext = React.createContext<LocaleContextValue | null>(null);
const translatedAttributes = ["aria-label", "placeholder", "title"] as const;
const textState = new WeakMap<Text, { source: string; translated: string }>();
const attributeState = new WeakMap<Element, Map<string, { source: string; translated: string }>>();

function preserveWhitespace(source: string, translated: string): string {
  const leading = source.match(/^\s*/)?.[0] ?? "";
  const trailing = source.match(/\s*$/)?.[0] ?? "";
  return `${leading}${translated}${trailing}`;
}

function shouldSkip(node: Node): boolean {
  const element = node instanceof Element ? node : node.parentElement;
  return Boolean(element?.closest("script, style, code, pre, [data-i18n-skip]"));
}

function applyText(node: Text, locale: AppLocale) {
  if (shouldSkip(node) || !node.data.trim()) return;
  let state = textState.get(node);
  if (!state) {
    state = { source: node.data, translated: node.data };
    textState.set(node, state);
  } else if (node.data !== state.source && node.data !== state.translated) {
    state.source = node.data;
  }
  const sourceTrimmed = state.source.trim();
  const translated =
    locale === "en" ? state.source : preserveWhitespace(state.source, translateMessage(sourceTrimmed, locale));
  state.translated = translated;
  if (node.data !== translated) node.data = translated;
}

function applyAttributes(element: Element, locale: AppLocale) {
  if (shouldSkip(element)) return;
  let states = attributeState.get(element);
  if (!states) {
    states = new Map();
    attributeState.set(element, states);
  }
  for (const attribute of translatedAttributes) {
    const current = element.getAttribute(attribute);
    if (!current?.trim()) continue;
    let state = states.get(attribute);
    if (!state) {
      state = { source: current, translated: current };
      states.set(attribute, state);
    } else if (current !== state.source && current !== state.translated) {
      state.source = current;
    }
    const translated = locale === "en" ? state.source : translateMessage(state.source, locale);
    state.translated = translated;
    if (current !== translated) element.setAttribute(attribute, translated);
  }
}

function applyTree(root: Node, locale: AppLocale) {
  if (root instanceof Text) {
    applyText(root, locale);
    return;
  }
  if (!(root instanceof Element) || shouldSkip(root)) return;
  applyAttributes(root, locale);
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_ELEMENT | NodeFilter.SHOW_TEXT);
  let current = walker.nextNode();
  while (current) {
    if (current instanceof Text) applyText(current, locale);
    else if (current instanceof Element) applyAttributes(current, locale);
    current = walker.nextNode();
  }
}

export function LocaleProvider({ children }: { children: React.ReactNode }) {
  const [locale, setLocaleState] = React.useState<AppLocale>(DEFAULT_LOCALE);

  React.useEffect(() => {
    const stored = normalizeLocale(window.localStorage.getItem(LOCALE_STORAGE_KEY));
    const detected = normalizeLocale(window.navigator.language);
    setLocaleState(stored ?? detected ?? DEFAULT_LOCALE);
  }, []);

  const setLocale = React.useCallback((next: AppLocale) => {
    window.localStorage.setItem(LOCALE_STORAGE_KEY, next);
    setLocaleState(next);
  }, []);

  React.useEffect(() => {
    document.documentElement.lang = locale;
    document.documentElement.dataset.locale = locale;
    document.title = translateKey("app.title", locale);
    applyTree(document.body, locale);

    const observer = new MutationObserver((mutations) => {
      for (const mutation of mutations) {
        if (mutation.type === "characterData") applyText(mutation.target as Text, locale);
        if (mutation.type === "attributes" && mutation.target instanceof Element)
          applyAttributes(mutation.target, locale);
        for (const node of mutation.addedNodes) applyTree(node, locale);
      }
    });
    observer.observe(document.body, {
      subtree: true,
      childList: true,
      characterData: true,
      attributes: true,
      attributeFilter: [...translatedAttributes],
    });
    return () => observer.disconnect();
  }, [locale]);

  const value = React.useMemo<LocaleContextValue>(
    () => ({ locale, setLocale, t: (key, values) => translateKey(key, locale, values) }),
    [locale, setLocale],
  );

  return <LocaleContext.Provider value={value}>{children}</LocaleContext.Provider>;
}

export function useLocale() {
  const context = React.useContext(LocaleContext);
  if (!context) throw new Error("useLocale must be used inside LocaleProvider");
  return context;
}
