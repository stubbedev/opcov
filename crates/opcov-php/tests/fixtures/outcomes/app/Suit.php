<?php

namespace App;

enum Suit
{
    case Hearts;
    case Spades;

    public function label(): string
    {
        return match ($this) {
            self::Hearts => 'hearts',
            Suit::Spades => 'spades',
        };
    }
}
