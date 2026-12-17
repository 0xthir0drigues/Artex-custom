import type { ReactNode } from "react";

import { LanguageSwitcher } from "@/components/language-switcher";

export default function AuthLayout({ children }: { readonly children: ReactNode }) {
  return (
    <div className="relative min-h-dvh">
      <div className="fixed top-3 right-3 z-50 rounded-md border bg-background/90 shadow-sm backdrop-blur">
        <LanguageSwitcher />
      </div>
      {children}
    </div>
  );
}
