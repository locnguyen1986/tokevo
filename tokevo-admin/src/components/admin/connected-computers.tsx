import { useCallback, useEffect, useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  Badge,
  Button,
  SectionCard,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  toast,
} from "@tokevo/ui";
import { computersService, type ConnectedComputer } from "@/services/computers-service";

const REFRESH_MS = 15_000;

export function ConnectedComputers({
  providerAddresses,
  onAdd,
}: {
  providerAddresses: string[];
  onAdd: (computer: ConnectedComputer) => void;
}) {
  const [computers, setComputers] = useState<ConnectedComputer[]>([]);
  const [toRemove, setToRemove] = useState<ConnectedComputer | null>(null);

  const load = useCallback(async () => {
    try {
      setComputers(await computersService.list());
    } catch {
      setComputers((current) => current.map((c) => ({ ...c, online: false })));
    }
  }, []);

  useEffect(() => {
    void load();
    const timer = setInterval(() => void load(), REFRESH_MS);
    return () => clearInterval(timer);
  }, [load]);

  const remove = async (computer: ConnectedComputer) => {
    try {
      await computersService.remove(computer.id);
      toast.success(`${computer.name} was removed`);
    } catch {
      toast.error(`${computer.name} could not be removed`);
    }
    setToRemove(null);
    await load();
  };

  if (computers.length === 0) return null;
  return (
    <SectionCard
      title="Connected computers"
      description="Computers that share a local model with tokevo connect. One serves requests only after you add it as a provider, and then it receives the prompts of everyone who uses its models."
    >
      <Table data-testid="connected-computers">
        <TableHeader>
          <TableRow>
            <TableHead>Computer</TableHead>
            <TableHead>Models</TableHead>
            <TableHead>Owner</TableHead>
            <TableHead>State</TableHead>
            <TableHead className="text-right">Actions</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {computers.map((computer) => (
            <TableRow key={computer.id}>
              <TableCell>
                <div>{computer.name}</div>
                <div className="font-mono text-xs text-muted-foreground">{computer.id}</div>
              </TableCell>
              <TableCell className="font-mono text-xs">{computer.models.join(", ")}</TableCell>
              <TableCell className="text-xs text-muted-foreground">
                User {computer.user_id}, organization {computer.organization_id}
              </TableCell>
              <TableCell>
                <Badge variant={computer.online ? "secondary" : "outline"}>{computer.online ? "Online" : "Offline"}</Badge>
                {!computer.online && (
                  <div className="mt-1 text-xs text-muted-foreground">
                    Last seen {new Date(computer.last_seen_at).toLocaleString()}
                  </div>
                )}
              </TableCell>
              <TableCell>
                <div className="flex items-center justify-end gap-2">
                  {providerAddresses.includes(computer.base_url) ? (
                    <span className="text-xs text-muted-foreground">Added as a provider</span>
                  ) : (
                    <Button size="sm" variant="outline" disabled={!computer.online} onClick={() => onAdd(computer)}>
                      <Plus className="mr-2 h-4 w-4" />
                      Add as provider
                    </Button>
                  )}
                  <Button size="sm" variant="ghost" aria-label={`Remove ${computer.name}`} onClick={() => setToRemove(computer)}>
                    <Trash2 className="h-4 w-4" />
                  </Button>
                </div>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      <AlertDialog open={toRemove !== null} onOpenChange={(open) => !open && setToRemove(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Remove {toRemove?.name}?</AlertDialogTitle>
            <AlertDialogDescription>
              It is disconnected now. Its owner can register it again with tokevo connect. A provider that uses it stays and
              answers with an error until you delete it.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction onClick={() => toRemove && void remove(toRemove)}>Remove</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </SectionCard>
  );
}
