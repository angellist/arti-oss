// Streamed in place of the page while its server fetches run, so the shell
// paints at once. Only for routes that never call notFound() or redirect():
// after the shell streams, those can no longer set a 404 or 3xx status.
export default function PageSkeleton() {
  return (
    <main aria-busy="true" aria-label="loading" className="min-h-screen bg-white">
      <div className="border-b border-neutral-200 bg-neutral-50 px-6 py-3">
        <div className="h-4 w-48 animate-pulse rounded bg-neutral-200" />
      </div>
      <div className="space-y-3 px-6 py-5">
        {[72, 64, 80, 56, 68, 60, 76, 52].map((w, i) => (
          <div key={i} className="h-3 animate-pulse rounded bg-neutral-100" style={{ width: `${w}%` }} />
        ))}
      </div>
    </main>
  );
}
