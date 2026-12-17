"use client";

import Link from "next/link";

import { Button } from "@/components/ui/button";
import { useLocale } from "@/lib/i18n/locale-provider";

export default function NotFound() {
  const { t } = useLocale();
  return (
    <div className="flex h-dvh flex-col items-center justify-center space-y-2 text-center">
      <h1 className="font-semibold text-2xl">{t("errors.notFoundTitle")}</h1>
      <p className="text-muted-foreground">{t("errors.notFoundDescription")}</p>
      <Link prefetch={false} replace href="/function/tasks">
        <Button variant="outline">{t("errors.goHome")}</Button>
      </Link>
    </div>
  );
}
