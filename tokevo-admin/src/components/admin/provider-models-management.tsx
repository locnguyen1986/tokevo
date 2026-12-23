import { useEffect, useRef, useState } from "react";
import { Link } from "@tanstack/react-router";
import {
  ArrowLeft,
  ChevronLeft,
  ChevronRight,
  Box,
  ExternalLink,
  Loader2,
  MoreHorizontal,
  Pencil,
  RefreshCw,
  Search,
} from "lucide-react";
import { Alert, AlertDescription, AlertTitle, Button, Checkbox, PageHeader, toast } from "@tokevo/ui";
import { Input } from "@tokevo/ui";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@tokevo/ui";
import {
  DropDrawer,
  DropDrawerContent,
  DropDrawerItem,
  DropDrawerTrigger,
} from "@interfaces/ui/dropdrawer";
import {
  modelAliasService,
  providerModelService,
  providerManagementService,
} from "@/services/admin-service";
import { fetchAllPages } from "@/lib/fetch-all-pages";
import { formatUnitPrice } from "./models/catalog-model";

const PAGE_SIZE = 20;

const CATEGORIES = [
  { value: "tokevo", label: "Tokevo" },
  { value: "legacy", label: "Legacy" },
];

interface ModelFormData {
  model_display_name: string;
  // The one client-visible alias of the model (empty = none). Saved through
  // the aliases API, not the provider-model PATCH, because it belongs to the
  // model id and is shared by every provider serving it.
  alias: string;
  category: string;
  category_order_number: number | undefined;
  model_order_number: number | undefined;
  context_length: number | undefined;
  max_completion_tokens: number | undefined;
}

const defaultFormData: ModelFormData = {
  model_display_name: "",
  alias: "",
  category: "",
  category_order_number: undefined,
  model_order_number: undefined,
  context_length: undefined,
  max_completion_tokens: undefined,
};

export function ProviderModelsManagement() {
  const [models, setModels] = useState<ProviderModel[]>([]);
  const [aliases, setAliases] = useState<Record<string, string>>({});
  // Model ids whose alias a synced model has since taken as its own id.
  const [shadowedAliases, setShadowedAliases] = useState<Set<string>>(new Set());
  const [providers, setProviders] = useState<Provider[]>([]);
  const [isLoading, setIsLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [searchQuery, setSearchQuery] = useState("");
  const [selectedProvider, setSelectedProvider] = useState<string>("");
  const [activeFilter, setActiveFilter] = useState<"all" | "active" | "inactive">("all");
  const [supportsImagesFilter, setSupportsImagesFilter] = useState(false);
  const [page, setPage] = useState(1);

  // Dialog states
  const [editDialogOpen, setEditDialogOpen] = useState(false);
  const [modelToEdit, setModelToEdit] = useState<ProviderModel | null>(null);

  // Form state
  const [formData, setFormData] = useState<ModelFormData>(defaultFormData);
  const [isSubmitting, setIsSubmitting] = useState(false);

  useEffect(() => {
    loadProviders();
  }, []);

  useEffect(() => {
    loadModels();
  }, [selectedProvider, activeFilter, supportsImagesFilter]);

  async function loadProviders() {
    try {
      const response = await providerManagementService.listProviders();
      setProviders(response.data || []);
    } catch (err) {
      console.error("Failed to load providers:", err);
    }
  }

  const latestLoad = useRef(0);

  async function loadModels() {
    const request = ++latestLoad.current;
    try {
      setIsLoading(true);
      setError(null);
      const params: NonNullable<Parameters<typeof providerModelService.listProviderModels>[0]> = {};
      if (selectedProvider) {
        params.provider_id = selectedProvider;
      }
      if (activeFilter !== "all") {
        params.active = activeFilter === "active";
      }
      if (supportsImagesFilter) {
        params.supports_images = true;
      }
      // Every row is read, not one page: the search below covers them all.
      const rows = await fetchAllPages(
        (offset, limit) => providerModelService.listProviderModels({ ...params, offset, limit }),
        { limit: 500, maxPages: 40 },
      );
      if (request !== latestLoad.current) return;
      setModels(rows);
      // Aliases are presentation data; a failure here must not hide the models.
      try {
        const aliasRows = await modelAliasService.listModelAliases();
        setAliases(
          Object.fromEntries(aliasRows.map((row) => [row.model_public_id, row.alias])),
        );
        setShadowedAliases(
          new Set(aliasRows.filter((row) => row.shadowed).map((row) => row.model_public_id)),
        );
      } catch (aliasErr) {
        console.error("Failed to load model aliases:", aliasErr);
      }
    } catch (err) {
      if (request !== latestLoad.current) return;
      console.error("Failed to load models:", err);
      setError("Failed to load provider models");
    } finally {
      if (request === latestLoad.current) setIsLoading(false);
    }
  }

  async function handleUpdate() {
    if (!modelToEdit) return;

    try {
      setIsSubmitting(true);

      const updateData: Parameters<typeof providerModelService.updateProviderModel>[1] = {
        model_display_name: formData.model_display_name,
        category: formData.category,
        category_order_number: formData.category_order_number,
        model_order_number: formData.model_order_number,
        token_limits: {
          context_length: formData.context_length,
          max_completion_tokens: formData.max_completion_tokens,
        },
      };

      await providerModelService.updateProviderModel(modelToEdit.id, updateData);

      // The model is saved at this point. The alias is a separate call, so a
      // rejected alias (409: another model holds it, or it is a model id) must
      // not read as "nothing was saved": say which half failed and why, and
      // keep the dialog open so the alias can be corrected.
      const nextAlias = formData.alias.trim().toLowerCase();
      const currentAlias = aliases[modelToEdit.model_public_id] ?? "";
      if (nextAlias !== currentAlias) {
        try {
          if (nextAlias) {
            await modelAliasService.setModelAlias(modelToEdit.model_public_id, nextAlias);
          } else {
            await modelAliasService.clearModelAlias(modelToEdit.model_public_id);
          }
        } catch (aliasErr) {
          console.error("Failed to update model alias:", aliasErr);
          const reason = aliasErr instanceof Error && aliasErr.message ? aliasErr.message : "unknown error";
          toast.error(`Model saved; alias not saved: ${reason}`);
          await loadModels();
          return;
        }
      }

      setEditDialogOpen(false);
      setModelToEdit(null);
      resetForm();
      toast.success("Model updated");
      await loadModels();
    } catch (err) {
      console.error("Failed to update model:", err);
      toast.error("Failed to update model");
    } finally {
      setIsSubmitting(false);
    }
  }

  function resetForm() {
    setFormData(defaultFormData);
  }

  function openEditDialog(model: ProviderModel) {
    setModelToEdit(model);
    setFormData({
      model_display_name: model.model_display_name,
      alias: aliases[model.model_public_id] ?? "",
      category: model.category || "",
      category_order_number: model.category_order_number,
      model_order_number: model.model_order_number,
      context_length: model.token_limits?.context_length,
      max_completion_tokens: model.token_limits?.max_completion_tokens,
    });
    setEditDialogOpen(true);
  }

  const filteredModels = models.filter(
    (m) =>
      m.model_display_name?.toLowerCase().includes(searchQuery.toLowerCase()) ||
      m.model_public_id?.toLowerCase().includes(searchQuery.toLowerCase()) ||
      m.provider_vendor?.toLowerCase().includes(searchQuery.toLowerCase())
  );

  const totalPages = Math.ceil(filteredModels.length / PAGE_SIZE);
  const currentPage = Math.min(page, Math.max(totalPages, 1));
  const visibleModels = filteredModels.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE);

  if (isLoading && models.length === 0) {
    return (
      <div className="flex items-center justify-center min-h-[400px]">
        <div className="text-center">
          <Loader2 className="w-8 h-8 animate-spin mx-auto mb-4 text-primary" />
          <p className="text-sm text-muted-foreground">Loading models...</p>
        </div>
      </div>
    );
  }

  if (error) {
    return (
      <div className="rounded-lg border border-destructive/50 bg-destructive/10 p-6">
        <h3 className="text-lg font-semibold text-destructive mb-2">Error</h3>
        <p className="text-sm text-muted-foreground">{error}</p>
        <Button onClick={loadModels} variant="outline" className="mt-4">
          Retry
        </Button>
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <div className="flex items-center gap-4">
        <Link to="/models">
          <Button variant="ghost" size="sm">
            <ArrowLeft className="w-4 h-4 mr-2" />
            Back to Models
          </Button>
        </Link>
      </div>

      <PageHeader
        title="Provider Models"
        description="Every model row of every provider, with its current price. A name or alias you change can take up to 30 seconds to reach every API server."
      />

      <Alert>
        <AlertTitle>Prices and activation are set in the Models area</AlertTitle>
        <AlertDescription>
          <p>
            Sell prices, costs, activation, pausing and offering order are managed per model and offering. This
            page shows prices and activation read-only and edits names, aliases, categories and token limits.
            Open{" "}
            <Link to="/models" className="underline underline-offset-2">
              Models
            </Link>{" "}
            to change a price or take an offering in or out of service.
          </p>
        </AlertDescription>
      </Alert>

      {/* Filters */}
      <div className="flex flex-wrap items-center gap-4">
        <div className="relative flex-1 min-w-[200px] max-w-sm">
          <Search className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-muted-foreground" />
          <Input
            placeholder="Search models..."
            value={searchQuery}
            onChange={(e) => {
              setSearchQuery(e.target.value);
              setPage(1);
            }}
            className="pl-9"
          />
        </div>

        <select
          value={selectedProvider}
          onChange={(e) => {
            setSelectedProvider(e.target.value);
            setPage(1);
          }}
          className="flex h-10 rounded-md border border-input bg-background px-3 py-2 text-sm"
        >
          <option value="">All Providers</option>
          {providers.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </select>

        <div className="flex items-center gap-2 border rounded-md p-1">
          <Button
            variant={activeFilter === "all" ? "secondary" : "ghost"}
            size="sm"
            onClick={() => {
              setActiveFilter("all");
              setPage(1);
            }}
          >
            All
          </Button>
          <Button
            variant={activeFilter === "active" ? "secondary" : "ghost"}
            size="sm"
            onClick={() => {
              setActiveFilter("active");
              setPage(1);
            }}
          >
            Active
          </Button>
          <Button
            variant={activeFilter === "inactive" ? "secondary" : "ghost"}
            size="sm"
            onClick={() => {
              setActiveFilter("inactive");
              setPage(1);
            }}
          >
            Inactive
          </Button>
        </div>

        <div className="flex items-center gap-2">
          <Checkbox
            id="supportsImages"
            checked={supportsImagesFilter}
            onCheckedChange={(checked) => {
              setSupportsImagesFilter(checked === true);
              setPage(1);
            }}
          />
          <label htmlFor="supportsImages" className="text-sm cursor-pointer">
            Vision Only
          </label>
        </div>

        <Button variant="outline" onClick={loadModels}>
          <RefreshCw className="w-4 h-4 mr-2" />
          Refresh
        </Button>

        {(searchQuery || selectedProvider || activeFilter !== "all" || supportsImagesFilter) && (
          <Button
            variant="ghost"
            size="sm"
            onClick={() => {
              setSearchQuery("");
              setSelectedProvider("");
              setActiveFilter("all");
              setSupportsImagesFilter(false);
              setPage(1);
            }}
          >
            Clear Filters
          </Button>
        )}
      </div>

      <div className="flex items-center justify-between">
        <div className="text-sm text-muted-foreground">
          Showing {visibleModels.length} of {filteredModels.length} models
        </div>
      </div>

      {/* Models Table */}
      <div className="border rounded-lg overflow-hidden">
        <table className="w-full">
          <thead className="bg-muted/50">
            <tr>
              <th className="text-left p-4 font-medium">Model</th>
              <th className="text-left p-4 font-medium">Provider</th>
              <th className="text-left p-4 font-medium">Status</th>
              <th className="text-left p-4 font-medium">Category</th>
              <th className="text-left p-4 font-medium">Pricing</th>
              <th className="text-left p-4 font-medium">Context</th>
              <th className="text-right p-4 font-medium">Actions</th>
            </tr>
          </thead>
          <tbody className="divide-y">
            {filteredModels.length === 0 ? (
              <tr>
                <td colSpan={7} className="text-center py-12 text-muted-foreground">
                  {searchQuery ? "No models match your search" : "No models found"}
                </td>
              </tr>
            ) : (
              visibleModels.map((model) => (
                <tr key={model.id} className="hover:bg-muted/30">
                  <td className="p-4">
                    <div className="flex items-center gap-3">
                      <div className="bg-green-100 dark:bg-green-900/20 p-2 rounded">
                        <Box className="w-4 h-4 text-green-600" />
                      </div>
                      <div>
                        <div className="font-medium">
                          <code className="text-sm bg-muted px-1.5 py-0.5 rounded">
                            {model.model_public_id}
                          </code>
                        </div>
                        {aliases[model.model_public_id] && (
                          <div className="text-xs text-muted-foreground mt-0.5">
                            listed as{" "}
                            <code className="bg-muted px-1 py-0.5 rounded">
                              {aliases[model.model_public_id]}
                            </code>
                            {shadowedAliases.has(model.model_public_id) && (
                              <span
                                className="ml-1.5 text-destructive"
                                title="A synced model now uses this alias as its id, so requests naming it go to that model and /v1/models lists this one under its id. Change or clear the alias."
                              >
                                shadowed by a model id
                              </span>
                            )}
                          </div>
                        )}
                        {model.model_display_name && model.model_display_name !== model.model_public_id && (
                          <div className="text-sm text-muted-foreground mt-0.5">
                            {model.model_display_name}
                          </div>
                        )}
                        {model.model_catalog_id && (
                          <Link
                            to="/models"
                            className="text-xs text-primary hover:underline inline-flex items-center gap-1 mt-1"
                          >
                            Prices and activation in Models
                            <ExternalLink className="w-3 h-3" />
                          </Link>
                        )}
                      </div>
                    </div>
                  </td>
                  <td className="p-4 text-muted-foreground">
                    {model.provider_vendor || "Unknown"}
                  </td>
                  <td className="p-4">
                    <span
                      className={`px-2 py-0.5 text-xs rounded-full ${
                        model.active
                          ? "bg-green-100 text-green-700 dark:bg-green-900/20 dark:text-green-400"
                          : "bg-gray-100 text-gray-600 dark:bg-gray-800 dark:text-gray-400"
                      }`}
                    >
                      {model.active ? "Active" : "Inactive"}
                    </span>
                  </td>
                  <td className="p-4">
                    <span className="px-2 py-0.5 text-xs rounded-full bg-blue-100 text-blue-700 dark:bg-blue-900/20 dark:text-blue-400">
                      {model.category || "-"}
                    </span>
                  </td>
                  <td className="p-4 text-sm text-muted-foreground">
                    {/* Read-only: prices and activation are set in the Models area. */}
                    <div className="space-y-0.5">
                      {model.pricing?.lines?.length
                        ? model.pricing.lines.map((line) => <div key={line.unit}>{formatUnitPrice(line)}</div>)
                        : "-"}
                    </div>
                  </td>
                  <td className="p-4 text-muted-foreground">
                    {model.token_limits?.context_length
                      ? `${(model.token_limits.context_length / 1000).toFixed(0)}K`
                      : "-"}
                  </td>
                  <td className="p-4 text-right">
                    <DropDrawer>
                      <DropDrawerTrigger asChild>
                        <Button variant="ghost" size="sm" aria-label={`Actions for ${model.model_public_id}`}>
                          <MoreHorizontal className="w-4 h-4" />
                        </Button>
                      </DropDrawerTrigger>
                      <DropDrawerContent className="w-48">
                        <DropDrawerItem onClick={() => openEditDialog(model)}>
                          <div className="flex gap-2 items-center">
                            <Pencil className="w-4 h-4" />
                            <span>Edit</span>
                          </div>
                        </DropDrawerItem>
                      </DropDrawerContent>
                    </DropDrawer>
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>

      {/* Pagination */}
      {totalPages > 1 && (
        <div className="flex items-center justify-between">
          <div className="text-sm text-muted-foreground">
            Page {currentPage} of {totalPages}
          </div>
          <div className="flex gap-2">
            <Button
              variant="outline"
              size="sm"
              onClick={() => setPage(currentPage - 1)}
              disabled={currentPage <= 1}
            >
              <ChevronLeft className="w-4 h-4 mr-1" />
              Previous
            </Button>
            <Button
              variant="outline"
              size="sm"
              onClick={() => setPage(currentPage + 1)}
              disabled={currentPage >= totalPages}
            >
              Next
              <ChevronRight className="w-4 h-4 ml-1" />
            </Button>
          </div>
        </div>
      )}

      {/* Edit Provider Model Dialog */}
      <Dialog
        open={editDialogOpen}
        onOpenChange={(open) => {
          if (!open) {
            setEditDialogOpen(false);
            setModelToEdit(null);
            resetForm();
          }
        }}
      >
        <DialogContent className="sm:max-w-[600px] max-h-[90vh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>Edit Provider Model</DialogTitle>
          </DialogHeader>
          <div className="grid gap-4 py-4">
            <div className="grid gap-2">
              <label className="text-sm font-medium">Display Name</label>
              <Input
                value={formData.model_display_name}
                onChange={(e) =>
                  setFormData({ ...formData, model_display_name: e.target.value })
                }
                placeholder="Model Display Name"
              />
            </div>

            <div className="grid gap-2">
              <label className="text-sm font-medium">Public alias</label>
              <Input
                value={formData.alias}
                onChange={(e) =>
                  setFormData({ ...formData, alias: e.target.value })
                }
                placeholder={
                  modelToEdit
                    ? `${modelToEdit.model_public_id}[1m]`
                    : "vendor/model[tag]"
                }
              />
              <p className="text-xs text-muted-foreground">
                Shown in /v1/models instead of the model id. Requests naming
                either the alias or the id reach this model; usage and pricing
                stay on the id. Leave empty for none.
              </p>
            </div>

            <div className="grid gap-2">
              <label className="text-sm font-medium">Category</label>
              <Input
                value={formData.category}
                onChange={(e) =>
                  setFormData({ ...formData, category: e.target.value })
                }
                list="category-options"
                placeholder="Select or type custom category"
              />
              <datalist id="category-options">
                {CATEGORIES.map((cat) => (
                  <option key={cat.value} value={cat.value} />
                ))}
              </datalist>
              <p className="text-xs text-muted-foreground">
                Select from predefined options or type a custom category
              </p>
            </div>

            <div className="grid grid-cols-2 gap-4">
              <div className="grid gap-2">
                <label className="text-sm font-medium">Category Order Number</label>
                <Input
                  type="number"
                  value={formData.category_order_number ?? ""}
                  onChange={(e) =>
                    setFormData({
                      ...formData,
                      category_order_number: e.target.value ? parseInt(e.target.value) : undefined,
                    })
                  }
                  placeholder="0"
                />
                <p className="text-xs text-muted-foreground">
                  Sort order for the category
                </p>
              </div>
              <div className="grid gap-2">
                <label className="text-sm font-medium">Model Order Number</label>
                <Input
                  type="number"
                  value={formData.model_order_number ?? ""}
                  onChange={(e) =>
                    setFormData({
                      ...formData,
                      model_order_number: e.target.value ? parseInt(e.target.value) : undefined,
                    })
                  }
                  placeholder="0"
                />
                <p className="text-xs text-muted-foreground">
                  Sort order within the category
                </p>
              </div>
            </div>

            <div className="grid grid-cols-2 gap-4">
              <div className="grid gap-2">
                <label className="text-sm font-medium">Context Length</label>
                <Input
                  type="number"
                  value={formData.context_length ?? ""}
                  onChange={(e) =>
                    setFormData({
                      ...formData,
                      context_length: e.target.value ? parseInt(e.target.value) : undefined,
                    })
                  }
                  placeholder=""
                />
              </div>
              <div className="grid gap-2">
                <label className="text-sm font-medium">Max Output Tokens</label>
                <Input
                  type="number"
                  value={formData.max_completion_tokens ?? ""}
                  onChange={(e) =>
                    setFormData({
                      ...formData,
                      max_completion_tokens: e.target.value ? parseInt(e.target.value) : undefined,
                    })
                  }
                  placeholder=""
                />
              </div>
            </div>
          </div>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="outline">Cancel</Button>
            </DialogClose>
            <Button onClick={handleUpdate} disabled={isSubmitting}>
              {isSubmitting ? (
                <Loader2 className="w-4 h-4 animate-spin mr-2" />
              ) : null}
              Save Changes
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}

