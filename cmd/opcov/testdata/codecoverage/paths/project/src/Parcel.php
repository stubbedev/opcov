<?php

namespace App;

final class Parcel
{
    public function __construct(private int $weight)
    {
    }

    public function price(bool $express, array $extras): int
    {
        $price = $this->weight > 10 ? 20 : 10;
        foreach ($extras as $extra) {
            if ($extra > 0) {
                $price += $extra;
            }
        }
        if ($express) {
            $price *= 2;
        }
        return $price;
    }

    public function label(?string $city): string
    {
        if ($city === null) {
            return $this->unknown() ?: '-';
        }
        if (strlen($city) > 100) { // @codeCoverageIgnore
            return substr($city, 0, 100); // @codeCoverageIgnore
        }
        return $city === '' ? '?' : $city;
    }

    private function unknown(): string
    {
        return '';
    }
}
