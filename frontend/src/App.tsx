import { useEffect, useState } from "react";
import { Navigate, Route, Routes } from "react-router-dom";
import { restoreSession, type User } from "./api";
import { LoginPage } from "./pages/LoginPage";
import { WorkspacePage } from "./pages/WorkspacePage";

export default function App() {
  const [user, setUser] = useState<User | null>(null);
  const [ready, setReady] = useState(false);

  useEffect(() => {
    restoreSession()
      .then(setUser)
      .catch(() => setUser(null))
      .finally(() => setReady(true));
  }, []);

  if (!ready) {
    return <main className="flex min-h-screen items-center justify-center text-slate-600">Loading Runwell…</main>;
  }

  return (
    <Routes>
      <Route path="/login" element={user ? <Navigate to="/" replace /> : <LoginPage onLogin={setUser} />} />
      <Route
        path="/"
        element={user ? <WorkspacePage user={user} onLogout={() => setUser(null)} /> : <Navigate to="/login" replace />}
      />
    </Routes>
  );
}
