<?php

namespace App\Models;

use Illuminate\Database\Eloquent\Attributes\Scope;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\HasMany;

class Post extends Model
{
    use Publishable;

    protected static string $builder = PostBuilder::class;

    /** @param Builder<Post> $query */
    public function scopePublished(Builder $query): void
    {
    }

    /** @param Builder<Post> $query */
    #[Scope]
    protected function popular(Builder $query): void
    {
    }

    /** @param Builder<Post> $query */
    private function scopeHidden(Builder $query): void
    {
    }

    /** @param Builder<Post> $query */
    public function scopeWhere(Builder $query): void
    {
    }

    /** @param Builder<Post> $query */
    public function scopeFeatured(Builder $query): void
    {
    }

    public function featured(): bool
    {
        return true;
    }

    /** @param Builder<Post> $query */
    public function scopeArchived(Builder $query): void
    {
    }

    protected function archived(): bool
    {
        return false;
    }

    /** @param Builder<Post> $query */
    public function scopeTrending(Builder $query): void
    {
    }

    /** @param Builder<Post> $query */
    public function scopeThroughComments(Builder $query): void
    {
    }

    /** @param Builder<Post> $query */
    public function scopeIncrement(Builder $query): void
    {
    }

    /** @param Builder<Post> $query */
    public function scopeRecent(Builder $query): void
    {
    }

    /** @param Builder<Post> $query */
    public function scopeAuthor(Builder $query): void
    {
    }

    /** @param Builder<Post> $query */
    public function scopeMixed(Builder $query): void
    {
    }

    /** @param Builder<Post> $query */
    public function scopeDrafted(Builder $query): void
    {
    }

    /** @param Builder<Post> $query */
    public function scopeIncrementEach(Builder $query): void
    {
    }

    /** @param Builder<Post> $query */
    #[Scope]
    private function secret(Builder $query): void
    {
    }

    /** @return HasMany<Comment, $this> */
    public function comments(): HasMany
    {
        return $this->hasMany(Comment::class);
    }
}
