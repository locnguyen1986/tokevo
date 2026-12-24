import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { RouterProvider, createRouter } from "@tanstack/react-router";
import "./index.css";
import { NotFoundPage } from "./components/not-found-page";
import { RouteError } from "./components/route-error";
import { RoutePending } from "./components/route-pending";
import { installChunkReload } from "@tokevo/session/chunk-reload";
import { prefetchSignedInWorkspace } from "./lib/boot-prefetch";

import { routeTree } from "./routeTree.gen";

installChunkReload();

prefetchSignedInWorkspace(window.location.pathname);

const router = createRouter({
  routeTree,
  defaultNotFoundComponent: NotFoundPage,
  defaultPendingComponent: RoutePending,
  defaultErrorComponent: RouteError,
  defaultPreload: "intent",
});
for (const route of router.getMatchedRoutes(window.location.pathname)[0]) {
  void router.loadRouteChunk(route)?.catch(() => {});
}
router.subscribe("onResolved", () => {
  window.dispatchEvent(new Event("tokevo:oauth-navigation-clean"));
});

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router;
  }
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <RouterProvider router={router} />
  </StrictMode>,
);
