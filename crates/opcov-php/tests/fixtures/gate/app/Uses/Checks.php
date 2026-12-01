<?php

namespace App\Uses;

use App\Models\Blog\Article;
use App\Models\Comment;
use App\Models\Draft;
use App\Models\Post;
use App\Models\Reply;
use App\Models\Song;
use App\Models\Tag;
use App\Models\User;
use App\Models\Video;
use Illuminate\Support\Facades\Gate;

final class Checks
{
    public function run(User $user, Post $post, Comment $comment, Article $article, Tag $tag, Video $video, Draft $draft, Reply $reply, Song $song, string $ability, $unknown): void
    {
        Gate::allows('update', $post);
        $user->can('publish-draft', $post);
        Gate::denies('update', $comment);
        Gate::check('view', $article);
        Gate::allows('update', $tag);
        Gate::allows('update', $video);
        Gate::allows('update', [$draft]);
        Gate::allows('update', $reply);
        Gate::any(['view', 'delete'], $post);
        $user->can($ability, $post);
        Gate::allows('update', $unknown);
        Gate::allows('export');
        Gate::allows('export', $song);
        Gate::allows('download');
        Gate::allows('reports.view');
        Gate::allows('generate');
        $user->cannot('create', Post::class);
    }
}
