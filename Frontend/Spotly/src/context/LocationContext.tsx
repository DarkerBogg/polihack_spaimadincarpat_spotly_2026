import { createContext, type ReactNode, useCallback, useContext, useMemo, useState } from 'react';
import type { SearchArea } from '../lib/api';

export type Coords = { lat: number; lng: number };

// How far around the phone "use my location" searches
const NEARBY_RADIUS_METERS = 10_000;

type LocationContextValue = {
  city: string;
  // Set when the city came from the phone's position; cleared when the user types a city
  coords: Coords | null;
  setCity: (city: string) => void;
  setDetected: (city: string, coords: Coords) => void;
  // What to send to the search API, or null when no location is chosen
  searchArea: SearchArea | null;
};

const LocationContext = createContext<LocationContextValue>({
  city: '',
  coords: null,
  setCity: () => {},
  setDetected: () => {},
  searchArea: null,
});

// Shared location: shown in the header pill and set from the home screen
export function LocationProvider({ children }: { children: ReactNode }) {
  const [city, setCityState] = useState('');
  const [coords, setCoords] = useState<Coords | null>(null);

  const setCity = useCallback((value: string) => {
    setCityState(value);
    setCoords(null);
  }, []);

  const setDetected = useCallback((value: string, position: Coords) => {
    setCityState(value);
    setCoords(position);
  }, []);

  const value = useMemo<LocationContextValue>(() => {
    let searchArea: SearchArea | null = null;
    if (coords) searchArea = { ...coords, radiusMeters: NEARBY_RADIUS_METERS };
    else if (city.trim()) searchArea = { city: city.trim() };
    return { city, coords, setCity, setDetected, searchArea };
  }, [city, coords, setCity, setDetected]);

  return <LocationContext.Provider value={value}>{children}</LocationContext.Provider>;
}

export function useLocation() {
  return useContext(LocationContext);
}
