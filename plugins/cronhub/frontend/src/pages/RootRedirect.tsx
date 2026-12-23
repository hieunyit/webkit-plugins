import { TAB_PATHS } from '../lib/nav';
import { Redirect } from './RunsRedirect';

export default function RootRedirect() {
  return <Redirect to={TAB_PATHS.dashboard} />;
}
