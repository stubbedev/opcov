<?php

namespace App\Providers;

use App\Models\BuilderMixin;
use App\Models\Post;
use App\Models\Tag;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Relations\Relation;

final class Macros
{
    public function boot(Builder $builder): void
    {
        Builder::macro('recent', fn () => null);
        Relation::macro('pinned', fn () => null);
        Post::resolveRelationUsing('author', fn (Post $post) => null);
        Tag::resolveRelationUsing($this->relation(), fn (Tag $tag) => null);
        Builder::mixin(new BuilderMixin());
        $builder->macro('drafted', fn () => null);
    }

    private function relation(): string
    {
        return getenv('TAG_RELATION');
    }
}
