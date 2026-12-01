<?php

namespace App\Models;

use App\Casts\MoneyCast;
use App\Values\Badge;
use App\Values\Notes;
use App\Values\Tone;
use Illuminate\Database\Eloquent\Casts\AsCollection;
use Illuminate\Database\Eloquent\Casts\AsEnumCollection;
use Illuminate\Database\Eloquent\Casts\Attribute;
use Illuminate\Database\Eloquent\Model;

class Profile extends Model
{
    protected $casts = ['amount' => 'string'];

    protected function casts(): array
    {
        return [
            'tones' => AsEnumCollection::of(Tone::class),
            'labels' => AsEnumCollection::class.':'.Tone::class,
            'notes' => AsCollection::using(Notes::class),
            'amount' => MoneyCast::class,
        ];
    }

    protected function badge(): Attribute
    {
        return Attribute::make(get: fn (): Badge => new Badge());
    }

    protected function plain(): Attribute
    {
        return Attribute::make(get: fn () => new Badge());
    }
}
