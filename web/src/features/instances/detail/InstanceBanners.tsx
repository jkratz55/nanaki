import Alert from '@mui/material/Alert';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import { Link as RouterLink } from 'react-router';
import type { InstanceDetail } from '@/api/generated';
import { useSession } from '@/app/session/useSession';
import { ChangeDecision } from '@/features/changes';
import { bannersOf } from './banners';

interface InstanceBannersProps {
  instance: InstanceDetail;
}

/** Points out what the user should know about the instance before anything else. */
export function InstanceBanners({ instance }: InstanceBannersProps) {
  const { user } = useSession();
  const banners = bannersOf(instance);
  if (banners.length === 0) {
    return null;
  }
  return (
    <Stack sx={{ gap: 1, mb: 2 }}>
      {banners.map(({ key, severity, text, links, decidesOn }) => (
        <Alert
          key={key}
          severity={severity}
          role="status"
          action={user.isAdmin && decidesOn !== undefined && <ChangeDecision id={decidesOn} />}
        >
          {text}
          {links.map(({ label, to, isExternal }) => (
            <Link
              key={label}
              color="inherit"
              sx={{ ml: 2 }}
              {...(isExternal
                ? { href: to, target: '_blank', rel: 'noopener' }
                : { component: RouterLink, to })}
            >
              {label}
            </Link>
          ))}
        </Alert>
      ))}
    </Stack>
  );
}
