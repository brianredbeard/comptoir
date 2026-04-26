import { render, screen } from '@testing-library/react';
import { describe, it, expect } from 'vitest';
import { HealthBanner } from './HealthBanner';

describe('HealthBanner', () => {
  it('shows no banner when all components are healthy', () => {
    const { container } = render(<HealthBanner db="ok" spicedb="ok" providers="ok" />);
    expect(container.firstChild).toBeNull();
  });

  it('shows danger banner when providers unavailable', () => {
    render(<HealthBanner db="ok" spicedb="ok" providers="unavailable" />);
    expect(screen.getByText(/AI models unavailable/i)).toBeInTheDocument();
  });

  it('shows warning banner when spicedb has error', () => {
    render(<HealthBanner db="ok" spicedb="error" providers="ok" />);
    expect(screen.getByText(/Authorization service degraded/i)).toBeInTheDocument();
  });

  it('shows danger banner when db has error', () => {
    render(<HealthBanner db="error" spicedb="ok" providers="ok" />);
    expect(screen.getByText(/Database unavailable/i)).toBeInTheDocument();
  });
});
