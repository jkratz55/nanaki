import Grid from '@mui/material/Grid';
import Skeleton from '@mui/material/Skeleton';

/** Has the shape of the detail page while that is loading. */
export function InstanceDetailSkeleton() {
  return (
    <div role="status" aria-label="Loading the instance">
      <Skeleton variant="text" sx={{ typography: 'h5', width: '30%' }} />
      <Skeleton variant="text" sx={{ typography: 'body2', width: '20%', mb: 3 }} />
      <Grid container spacing={2}>
        {['status', 'connection', 'credentials', 'resources'].map((card) => (
          <Grid key={card} size={{ xs: 12, md: 6 }}>
            <Skeleton variant="rounded" sx={{ height: (theme) => theme.spacing(28) }} />
          </Grid>
        ))}
      </Grid>
    </div>
  );
}
