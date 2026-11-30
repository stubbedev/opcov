<?php

namespace App\Models;

use App\Casts\Hasher;
use App\Casts\MoneyCast;
use App\Values\Address;
use App\Values\Excerpt;
use App\Values\Headline;
use App\Values\Label;
use App\Values\Slug;
use App\Values\Status;
use Illuminate\Database\Eloquent\Attributes\CollectedBy;
use Illuminate\Database\Eloquent\Attributes\UseEloquentBuilder;
use Illuminate\Database\Eloquent\Casts\AsCollection;
use Illuminate\Database\Eloquent\Casts\AsEnumCollection;
use Illuminate\Database\Eloquent\Casts\Attribute;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\HasMany;

#[UseEloquentBuilder(PostBuilder::class)]
#[CollectedBy(PostCollection::class)]
class Post extends Model
{
    protected $casts = [
        'published_at' => 'datetime',
        'archived_at' => 'immutable_datetime',
        'reviewed_on' => 'date',
        'status' => Status::class,
        'tags' => AsCollection::class,
        'labels' => 'Illuminate\Database\Eloquent\Casts\AsEnumCollection:App\Values\Label',
        'price' => MoneyCast::class,
        'address' => Address::class,
        'headline' => 'string',
        'secret' => Hasher::class,
        'meta' => 'array',
        'views' => 'integer',
    ];

    public function getHeadlineAttribute(): Headline
    {
        return new Headline();
    }

    /** @return Attribute<Slug, never> */
    protected function slug(): Attribute
    {
        return Attribute::make(get: fn () => new Slug());
    }

    protected function excerpt(): Attribute
    {
        return Attribute::make(get: fn (): Excerpt => new Excerpt());
    }

    /** @return HasMany<Comment, $this> */
    public function comments(): HasMany
    {
        return $this->hasMany(Comment::class);
    }
}
