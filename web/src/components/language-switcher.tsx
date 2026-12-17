"use client";

import { Check, Languages } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import type { AppLocale } from "@/lib/i18n/catalog";
import { useLocale } from "@/lib/i18n/locale-provider";
import { cn } from "@/lib/utils";

const options: Array<{ locale: AppLocale; short: string }> = [
  { locale: "en", short: "EN" },
  { locale: "pt-BR", short: "PT" },
];

export function LanguageSwitcher({ className }: { className?: string }) {
  const { locale, setLocale, t } = useLocale();
  const selected = options.find((option) => option.locale === locale) ?? options[0];

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className={cn("gap-1.5 px-2", className)}
          aria-label={t("language.label")}
          title={t("language.label")}
        >
          <Languages className="size-4" />
          <span className="font-medium text-xs">{selected.short}</span>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-48">
        <DropdownMenuLabel>{t("language.label")}</DropdownMenuLabel>
        {options.map((option) => (
          <DropdownMenuItem key={option.locale} onClick={() => setLocale(option.locale)}>
            <span className="w-5 font-semibold text-xs">{option.short}</span>
            <span className="flex-1">
              {option.locale === "en" ? t("language.english") : t("language.portugueseBrazil")}
            </span>
            {locale === option.locale && <Check className="size-4" />}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
