import { AlertCircle, AlertTriangle, CheckCircle2 } from "lucide-react";

import type { WalletTone } from "./billing-presenters";

interface BillingBannerProps {
  tone: WalletTone;
  title: string;
  detail: string;
  children?: React.ReactNode;
}

// One banner, three tones. The tone is DECIDED BY THE PRESENTER and passed in,
// so the component cannot form its own opinion about how alarming a wallet
// state is — which is how a "no credit" warning and a "frozen" block end up
// looking the same.
const toneStyles: Record<
  WalletTone,
  { wrapper: string; iconTone: string; icon: React.ComponentType<{ className?: string }> }
> = {
  ok: {
    wrapper:
      "border-success/30 bg-success/10 text-foreground",
    iconTone: "text-success",
    icon: CheckCircle2,
  },
  warning: {
    wrapper:
      "border-warning/30 bg-warning/10 text-foreground",
    iconTone: "text-warning",
    icon: AlertTriangle,
  },
  blocked: {
    wrapper:
      "border-destructive/30 bg-destructive/10 text-foreground",
    iconTone: "text-destructive",
    icon: AlertCircle,
  },
};

export function BillingBanner({
  tone,
  title,
  detail,
  children,
}: BillingBannerProps) {
  const { wrapper, iconTone, icon: Icon } = toneStyles[tone];
  return (
    <div
      role="status"
      className={`flex gap-3 rounded-md border p-4 text-sm ${wrapper}`}
    >
      <Icon className={`mt-0.5 h-4 w-4 shrink-0 ${iconTone}`} />
      <div className="space-y-1">
        <p className="font-medium">{title}</p>
        <p className="opacity-90">{detail}</p>
        {children}
      </div>
    </div>
  );
}
