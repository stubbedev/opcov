<?php

namespace App\Uses;

use App\Http\Resources\Profiles;
use App\Http\Resources\TagList;
use App\Http\Resources\UserCollection;
use App\Http\Resources\UserResource;
use App\Models\Profile;
use App\Models\User;
use Illuminate\Support\Collection;

class Resources
{
    /**
     * @param Collection<int, User> $typed
     */
    public function make(User $user, Profile $profile, Collection $users, Collection $typed): void
    {
        new UserResource($user);
        UserResource::make($user);
        UserResource::collection($users);
        $user->toResource();
        $profile->toResource();
        $users->toResourceCollection(UserResource::class);
        new UserCollection($users);
        new TagList($users);
        new Profiles($users);
        $typed->toResourceCollection();
    }
}
