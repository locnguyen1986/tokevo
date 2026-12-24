import { createFileRoute } from "@tanstack/react-router";
import { MemberDetailPage } from "@/components/people/member-detail";
import { validateSearchRecord } from "@/lib/search-record";

export const Route = createFileRoute("/people/members_/$userId")({
  validateSearch: validateSearchRecord,
  component: MemberDetailPage,
});
