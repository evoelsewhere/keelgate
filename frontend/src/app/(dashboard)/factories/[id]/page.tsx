import { FactoryPage } from '../_components/detail/factory-page';

interface FactoryRouteProps {
  params: Promise<{ id: string }>;
}

export default async function FactoryRoute({ params }: FactoryRouteProps) {
  const { id } = await params;
  return <FactoryPage key={id} id={id} />;
}
