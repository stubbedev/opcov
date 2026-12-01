<?php

namespace App\Models;

use App\Casts\MoneyCast;
use App\Scopes\PublishedScope;
use App\Scopes\VisibleScope;
use Illuminate\Database\Eloquent\Attributes\ScopedBy;
use Illuminate\Database\Eloquent\Casts\Attribute;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Prunable;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\HasMany;

#[ScopedBy([PublishedScope::class])]
class Post extends Model
{
    use HasFactory;
    use Prunable;
    use Sluggable;

    protected $appends = ['summary'];

    protected $casts = ['price' => MoneyCast::class];

    /** @return HasMany<Comment, $this> */
    public function comments(): HasMany
    {
        return $this->hasMany(Comment::class);
    }

    /** @return BelongsTo<Author, $this> */
    public function author(): BelongsTo
    {
        return $this->belongsTo(Author::class);
    }

    public function getTitleAttribute(?string $value): string
    {
        return (string) $value;
    }

    public function setTitleAttribute(string $value): void
    {
    }

    protected function summary(): Attribute
    {
        return Attribute::make(get: fn (): string => 'summary');
    }

    protected static function booted(): void
    {
        static::addGlobalScope(new VisibleScope());
    }

    public function prunable()
    {
        return static::query();
    }

    protected function pruning(): void
    {
    }

    public function toArray()
    {
        return [];
    }
}
