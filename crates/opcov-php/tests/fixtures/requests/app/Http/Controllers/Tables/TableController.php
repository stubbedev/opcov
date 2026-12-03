<?php

namespace App\Http\Controllers\Tables;

use App\Http\Resources\UserResource;
use Illuminate\Contracts\Routing\ResponseFactory;
use Illuminate\Http\Resources\Json\ResourceCollection;

class TableController
{
    public function __construct(private ResponseFactory $responses)
    {
    }

    public function users(array $users)
    {
        return $this->responses->tableFrontend(UserResource::collection($users), ['name'], 200);
    }

    public function collected(ResourceCollection $collection)
    {
        return $this->responses->tableFrontend($collection, ['name'], 200);
    }

    public function loose($anything)
    {
        return $this->responses->tableLoose($anything, 200);
    }

    public function unwrapped(array $users)
    {
        return $this->responses->tableUnwrapped(UserResource::collection($users), 200);
    }

    public function made(UserResource $user)
    {
        return UserResource::make($user);
    }

    public function collection(array $users)
    {
        return UserResource::collection($users);
    }

    public function named(array $users)
    {
        return new \App\Http\Resources\UserCollection($users);
    }

    public function transformed(\App\Models\User $user)
    {
        return $user->toResource();
    }

    /**
     * @param \Illuminate\Support\Collection<int, \App\Models\User> $users
     */
    public function transformedCollection(\Illuminate\Support\Collection $users)
    {
        return $users->toResourceCollection();
    }

    /**
     * @param \Illuminate\Support\Collection<int, \App\Models\Profile> $profiles
     */
    public function transformedProfiles(\Illuminate\Support\Collection $profiles)
    {
        return $profiles->toResourceCollection();
    }

    public function transformedAs(\Illuminate\Support\Collection $users)
    {
        return $users->toResourceCollection(UserResource::class);
    }

    public function transformedOnly(\App\Models\User $user)
    {
        $user->toResource();

        return null;
    }

    /**
     * @param \Illuminate\Support\Collection<int, \App\Models\User> $users
     */
    public function collectingClosures(\Illuminate\Support\Collection $users)
    {
        return $users->map(function (\App\Models\User $user) {
            UserResource::make($user);

            return \App\Http\Resources\ProfileResource::make($user);
        });
    }

    /**
     * @param \Illuminate\Support\Collection<int, \App\Models\User> $users
     */
    public function collectingArrows(\Illuminate\Support\Collection $users)
    {
        return $users->map(fn (\App\Models\User $user) => \App\Http\Resources\ProfileResource::make(UserResource::make($user)));
    }

    public function profiles(array $profiles)
    {
        return \App\Http\Resources\ProfileResource::collection($profiles);
    }
}
