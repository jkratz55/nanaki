import { Component, type ReactNode } from 'react';
import { ErrorState } from '@/components/ErrorState';
import { reloadPage } from '../session/reloadPage';

interface ErrorBoundaryProps {
  children: ReactNode;
}

interface ErrorBoundaryState {
  error: Error | null;
}

/** The last resort: shows a message instead of an empty page if the application fails. */
export class ErrorBoundary extends Component<ErrorBoundaryProps, ErrorBoundaryState> {
  override state: ErrorBoundaryState = { error: null };

  static getDerivedStateFromError(cause: unknown): ErrorBoundaryState {
    return { error: cause instanceof Error ? cause : new Error(String(cause)) };
  }

  override render() {
    return this.state.error === null ? (
      this.props.children
    ) : (
      <ErrorState error={this.state.error} onRetry={reloadPage} />
    );
  }
}
