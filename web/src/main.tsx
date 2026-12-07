import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createRoot } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import { App } from './App';
import { Toaster } from './components/ui/sonner';
import { queryDefaults } from './queries';
import { installScrollbars } from './scrollbars';
import { installTheme } from './theme';
import './theme.css';

const queryClient = new QueryClient({
  defaultOptions: { queries: queryDefaults },
});

installTheme();
const removeScrollbars = installScrollbars();
import.meta.hot?.dispose(removeScrollbars);

createRoot(document.getElementById('app')!).render(
  <QueryClientProvider client={queryClient}>
    <BrowserRouter>
      <Toaster position="bottom-right" offset={{ bottom: 'calc(var(--toast-workspace-bottom, 12px) + 12px)' }} />
      <App />
    </BrowserRouter>
  </QueryClientProvider>,
);
