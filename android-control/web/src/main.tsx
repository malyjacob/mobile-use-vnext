import { createRoot } from 'react-dom/client';
import { App } from './App';
import './styles.css';

async function mount() {
  if (import.meta.env.DEV && !window.ControlNative) {
    const { installMock } = await import('./bridge/mock');
    installMock();
  }
  createRoot(document.getElementById('root')!).render(<App />);
}

void mount();
