import { enMessages } from "./locales/en.ts";
import { ptBRMessages } from "./locales/pt-BR.ts";

export { enMessages, ptBRMessages };
export type MessageKey = keyof typeof enMessages;
export type MessageValues = Record<string, string | number>;

export function interpolate(
	message: string,
	values: MessageValues = {},
): string {
	return message.replace(/\{([a-zA-Z0-9_]+)\}/g, (placeholder, name: string) =>
		Object.hasOwn(values, name) ? String(values[name]) : placeholder,
	);
}

export function translateKey(
	key: MessageKey,
	locale: "en" | "pt-BR",
	values?: MessageValues,
): string {
	const catalog = locale === "pt-BR" ? ptBRMessages : enMessages;
	return interpolate(catalog[key], values);
}

export const semanticPtBRByEnglish = new Map<string, string>(
	(Object.keys(enMessages) as MessageKey[]).map((key) => [
		enMessages[key],
		ptBRMessages[key],
	]),
);
