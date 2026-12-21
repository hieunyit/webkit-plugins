import { createRoot } from 'react-dom/client';
import { CronHub } from './CronHub';
import { fixtureReader } from './fixtures';

const scenario = new URLSearchParams(window.location.search).get('demo');
createRoot(document.getElementById('root')!).render(<CronHub reader={fixtureReader(scenario)} demo />);
