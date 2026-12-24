import { useState } from "react";
import { Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, Label, Textarea } from "@tokevo/ui";
import { MAX_ALLOWED_IPS, parseAllowedIps } from "./allowed-ips";

export function AllowedIpsDialog({ keyName, allowed, callerIp, onSave, onClose }: {
  keyName: string;
  allowed: string[];
  callerIp?: string;
  onSave: (allowed: string[]) => Promise<void>;
  onClose: () => void;
}) {
  const [text, setText] = useState(allowed.join("\n"));
  const [error, setError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);
  const entries = parseAllowedIps(text);
  const unchanged = entries.join() === allowed.join();

  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (entries.length > MAX_ALLOWED_IPS) {
      setError(`Enter at most ${MAX_ALLOWED_IPS} addresses. A range such as 203.0.113.0/24 covers many.`);
      return;
    }
    setPending(true);
    setError(null);
    try {
      await onSave(entries);
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "The addresses could not be saved. Try again.");
      setPending(false);
    }
  }

  return (
    <Dialog open onOpenChange={(open) => { if (!open && !pending) onClose(); }}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Where {keyName || "this key"} may be used</DialogTitle>
          <DialogDescription>
            Requests from any other address are refused, so a copied key is of no use elsewhere. Leave the list empty to accept any address.
          </DialogDescription>
        </DialogHeader>
        {error ? <p role="alert" className="text-sm text-destructive">{error}</p> : null}
        <form className="space-y-4" onSubmit={(event) => void submit(event)}>
          <div className="space-y-2">
            <Label htmlFor="allowed-ips">Addresses and ranges, one per line</Label>
            <Textarea
              id="allowed-ips"
              rows={5}
              className="font-mono text-sm"
              value={text}
              disabled={pending}
              spellCheck={false}
              placeholder={"203.0.113.9\n10.0.0.0/8"}
              onChange={(e) => { setText(e.target.value); setError(null); }}
            />
            {callerIp ? (
              <p className="text-xs text-muted-foreground">
                You are at <code>{callerIp}</code>.{" "}
                {entries.includes(callerIp) ? null : (
                  <Button type="button" variant="link" size="sm" className="h-auto p-0 text-xs" disabled={pending} onClick={() => setText([...entries, callerIp].join("\n"))}>
                    Add it
                  </Button>
                )}{" "}
                If that is not your address, whoever runs Tokevo has to name its proxy first; until then every request seems to come from the proxy.
              </p>
            ) : null}
          </div>
          <p className="text-xs text-muted-foreground">Applies to the next request.</p>
          <DialogFooter>
            <Button type="button" variant="outline" disabled={pending} onClick={onClose}>Cancel</Button>
            <Button type="submit" disabled={pending || unchanged}>{pending ? "Saving…" : entries.length === 0 ? "Accept any address" : "Save addresses"}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
