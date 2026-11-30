<?php

namespace App\Uses;

use App\Models\Article;
use App\Models\Author;
use App\Models\Comment;
use App\Models\Post;
use App\Models\Story;
use App\Models\Tag;

final class Reads
{
    public function builders(): void
    {
        Post::query()->published();
        Comment::query()->approved();
        Tag::query()->popular();
        Author::query()->active();
    }

    public function collections(Post $post): void
    {
        Post::query()->get()->featured();
        Post::all()->featured();
        $post->comments->pending();
        $post->comments()->get()->pending();
        Tag::query()->get()->trending();
        Author::query()->get()->ranked();
    }

    public function attributes(Post $post, Comment $comment, Tag $tag, Author $author): void
    {
        $post->published_at->format('Y');
        $post->archived_at->format('Y');
        $post->reviewed_on->format('Y');
        $post->created_at->format('Y');
        $post->status->label();
        $post->tags->sort();
        $post->labels->first()->tone();
        $post->price->cents();
        $post->address->city();
        $post->headline->shout();
        $post->slug->value();
        $post->excerpt->text();
        $post->secret->hash();
        $comment->note->shout();
        $tag->created_at->format('Y');
        $author->born_at->format('Y');
    }

    public function inherited(Article $article, Story $story): void
    {
        $article->published_at->format('Y');
        $story->published_at->format('Y');
        $article->comments->pending();
        $story->status->label();
    }
}
