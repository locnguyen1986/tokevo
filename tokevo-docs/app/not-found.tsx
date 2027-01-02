import { Tok } from './components/tok';

export default function NotFound() {
  return (
    <main className="flex flex-1 flex-col items-start justify-center gap-4 p-8 md:p-16">
      <Tok state="asleep" className="h-28" />
      <h1 className="text-2xl font-semibold">This page does not exist.</h1>
      <p className="text-fd-muted-foreground">The address may have changed. Search the documentation, or start from the beginning.</p>
      <a href="/docs/getting-started/introduction" className="font-medium underline underline-offset-4">Go to the introduction</a>
    </main>
  );
}
